package sourcemap

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/traceletsh/tracelet/internal/artifact"
	"github.com/traceletsh/tracelet/internal/blob"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
)

type Store interface {
	ProjectHasArtifacts(ctx context.Context, projectID int64) (bool, error)
	ArtifactFilesByDebugID(ctx context.Context, projectID int64, debugIDs []string) ([]store.ArtifactFile, error)
	ArtifactFilesByURL(ctx context.Context, projectID int64, release, dist string, urls []string) ([]store.ArtifactFile, error)
	BundleSourceMaps(ctx context.Context, bundleID int64, urls []string) ([]store.ArtifactFile, error)
	TouchArtifactBundles(ctx context.Context, ids []int64, at time.Time) error
}

type Options struct {
	Store  Store
	Blobs  blob.Store
	Logger *slog.Logger
	// CacheSize bounds the parsed source maps kept in memory, by the size of their files.
	CacheSize int64
	// LookupTTL is how long which source map a file has is remembered, and so how long a
	// new upload can take to be used.
	LookupTTL time.Duration
}

type Resolver struct {
	Options
	now      func() time.Time
	maps     *cache[mapKey, *Map]
	scopes   *cache[mapKey, scopes]
	lookups  *cache[lookupKey, lookup]
	projects *cache[int64, bool]

	mu      sync.Mutex
	touched map[int64]time.Time
}

const (
	maxLookups  = 50_000
	maxProjects = 10_000
	// touchInterval spaces out recording that a bundle is in use.
	touchInterval = time.Hour
	contextLines  = 5
	maxLineLength = 1024
	// maxSuffixes bounds the shorter paths a file is also looked up by.
	maxSuffixes = 10
)

func New(o Options) *Resolver {
	r := &Resolver{Options: o, now: time.Now, touched: map[int64]time.Time{}}
	r.maps = newCache[mapKey, *Map](o.CacheSize, 0, r.clock)
	r.scopes = newCache[mapKey, scopes](o.CacheSize, 0, r.clock)
	r.lookups = newCache[lookupKey, lookup](maxLookups, o.LookupTTL, r.clock)
	r.projects = newCache[int64, bool](maxProjects, o.LookupTTL, r.clock)
	return r
}

func (r *Resolver) clock() time.Time { return r.now() }

// Input is what resolving needs, whatever protocol the frames came in by.
type Input struct {
	ProjectID int64
	Release   string
	Dist      string
	// DebugIDs maps the paths and URLs frames give for files to the files' debug IDs.
	DebugIDs    map[string]string
	Stacktraces []*event.Stacktrace
}

type mapKey struct {
	org    int64
	sha256 string
}

type lookupKey struct {
	project             int64
	release, dist, path string
	debugID             string
}

// lookup is the source map found for a file, or why there is none.
type lookup struct {
	status event.SourceMapStatus
	file   store.ArtifactFile
	// minified is the file the map is for, when it was uploaded too; its functions name
	// frames.
	minified store.ArtifactFile
}

// ResolveEvent resolves the frames of a JavaScript event.
func (r *Resolver) ResolveEvent(ctx context.Context, e *event.Event) error {
	if e.Platform != event.PlatformJavaScript && e.Platform != event.PlatformNode {
		return nil
	}
	in := Input{ProjectID: e.ProjectID, Release: e.Release, Dist: e.Dist, DebugIDs: map[string]string{}}
	for _, img := range e.DebugImages {
		if id := artifact.NormalizeDebugID(img.DebugID); id != "" {
			in.DebugIDs[img.CodeFile] = id
		}
	}
	for i := range e.Exceptions {
		if st := e.Exceptions[i].Stacktrace; st != nil {
			in.Stacktraces = append(in.Stacktraces, st)
		}
	}
	if e.Stacktrace != nil {
		in.Stacktraces = append(in.Stacktraces, e.Stacktrace)
	}
	return r.Resolve(ctx, in)
}

// Resolve rewrites frames of minified files to where their code was written, keeping the
// frames as they came in as RawFrames, and notes on each frame it looked up whether that
// worked. When uploads cannot be read, it marks those frames with SourceMapError and returns
// the error, so the caller can try again later or keep the event as it is.
func (r *Resolver) Resolve(ctx context.Context, in Input) error {
	var paths []string
	for _, st := range in.Stacktraces {
		for _, f := range st.Frames {
			if p := framePath(f); eligible(p) && !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	if len(paths) == 0 {
		return nil
	}
	maps, err := r.mapsFor(ctx, in, paths)
	if errors.Is(err, errNoUploads) {
		return nil
	}
	if err != nil {
		markFailed(in.Stacktraces)
		return err
	}

	used := map[int64]bool{}
	for _, st := range in.Stacktraces {
		raw := slices.Clone(st.Frames)
		tokens := make([]*Token, len(st.Frames))
		named := make([]bool, len(st.Frames))
		changed := false
		for i, f := range st.Frames {
			p := framePath(f)
			if !eligible(p) {
				continue
			}
			found := maps[p]
			if found.m == nil {
				st.Frames[i].SourceMap = &event.FrameSourceMap{Status: found.status}
				continue
			}
			nf, tok, status := mapFrame(f, found.m, found.file.URL)
			if tok == nil {
				st.Frames[i].SourceMap = &event.FrameSourceMap{Status: status, URL: found.file.URL}
				continue
			}
			// The function around the position in the minified file, as it was named in the source.
			if name := found.scopes.functionName(found.m, pos{f.Lineno - 1, f.Colno - 1}); name != "" {
				nf.Function, named[i] = name, true
			}
			st.Frames[i], tokens[i], changed = nf, tok, true
			used[found.file.BundleID] = true
		}
		// Without the minified file, a frame's function is named where its caller called it:
		// the name of the identifier at the caller's position.
		for i := 1; i < len(st.Frames); i++ {
			if !named[i] && tokens[i] != nil && tokens[i-1] != nil && tokens[i-1].Name != "" {
				st.Frames[i].Function = tokens[i-1].Name
			}
		}
		if changed {
			st.RawFrames = raw
		}
	}
	r.touch(ctx, used)
	return nil
}

var errNoUploads = errors.New("the project has no uploads")

type foundMap struct {
	status event.SourceMapStatus
	file   store.ArtifactFile
	m      *Map
	scopes scopes
}

func (r *Resolver) mapsFor(ctx context.Context, in Input, paths []string) (map[string]foundMap, error) {
	has, ok := r.projects.get(in.ProjectID)
	if !ok {
		var err error
		if has, err = r.Store.ProjectHasArtifacts(ctx, in.ProjectID); err != nil {
			return nil, err
		}
		r.projects.put(in.ProjectID, has, 1)
	}
	if !has {
		return nil, errNoUploads
	}
	lookups, err := r.find(ctx, in, paths)
	if err != nil {
		return nil, err
	}
	out := make(map[string]foundMap, len(paths))
	for _, p := range paths {
		l := lookups[p]
		f := foundMap{status: l.status, file: l.file}
		if l.status == event.SourceMapResolved {
			m, status, err := r.load(ctx, l.file)
			if err != nil {
				return nil, err
			}
			f.m, f.status = m, status
			if m != nil && l.minified.SHA256 != "" {
				if f.scopes, err = r.loadScopes(ctx, l.minified); err != nil {
					return nil, err
				}
			}
		}
		out[p] = f
	}
	return out, nil
}

// find looks up the source map of each file: by its debug ID, else by the release, dist and
// URL of the minified file.
func (r *Resolver) find(ctx context.Context, in Input, paths []string) (map[string]lookup, error) {
	out := make(map[string]lookup, len(paths))
	key := func(p string) lookupKey {
		return lookupKey{project: in.ProjectID, release: in.Release, dist: in.Dist, path: p, debugID: in.DebugIDs[p]}
	}
	var missing, ids []string
	for _, p := range paths {
		if l, ok := r.lookups.get(key(p)); ok {
			out[p] = l
			continue
		}
		missing = append(missing, p)
		if id := in.DebugIDs[p]; id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}

	byID := map[string][]store.ArtifactFile{}
	if len(ids) > 0 {
		files, err := r.Store.ArtifactFilesByDebugID(ctx, in.ProjectID, ids)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			byID[f.DebugID] = append(byID[f.DebugID], f)
		}
	}
	var byURL []string
	for _, p := range missing {
		out[p] = lookup{status: event.SourceMapNotFound}
		if id := in.DebugIDs[p]; id != "" {
			l := pickMap(byID[id])
			if l.status == event.SourceMapResolved {
				out[p] = l
				continue
			}
			if l.status != "" {
				out[p] = l
			}
		}
		if in.Release != "" {
			byURL = append(byURL, p)
		}
	}
	if err := r.findByURL(ctx, in, byURL, out); err != nil {
		return nil, err
	}
	for _, p := range missing {
		r.lookups.put(key(p), out[p], 1)
	}
	return out, nil
}

// pickMap picks the newest source map of files with one debug ID, and the minified file of
// the same upload. When only the minified file was uploaded, the map is missing.
func pickMap(files []store.ArtifactFile) lookup {
	for _, f := range files {
		if f.Type != store.FileSourceMap {
			continue
		}
		l := lookup{status: event.SourceMapResolved, file: f}
		for _, g := range files {
			if g.Type == store.FileMinifiedSource && g.BundleID == f.BundleID {
				l.minified = g
				break
			}
		}
		return l
	}
	if len(files) > 0 {
		return lookup{status: event.SourceMapMissing}
	}
	return lookup{}
}

func (r *Resolver) findByURL(ctx context.Context, in Input, paths []string, out map[string]lookup) error {
	if len(paths) == 0 {
		return nil
	}
	cands := map[string][]string{}
	var all []string
	for _, p := range paths {
		cands[p] = candidates(p)
		for _, c := range cands[p] {
			if !slices.Contains(all, c) {
				all = append(all, c)
			}
		}
	}
	files, err := r.Store.ArtifactFilesByURL(ctx, in.ProjectID, in.Release, in.Dist, all)
	if err != nil {
		return err
	}
	minified := map[string]store.ArtifactFile{}
	for _, f := range files {
		if _, ok := minified[f.URL]; !ok && f.Type == store.FileMinifiedSource {
			minified[f.URL] = f
		}
	}
	for _, p := range paths {
		for _, c := range cands[p] {
			f, ok := minified[c]
			if !ok {
				continue
			}
			l, err := r.mapOf(ctx, in.ProjectID, f)
			if err != nil {
				return err
			}
			out[p] = l
			break
		}
	}
	return nil
}

// mapOf finds the source map of a minified file: the one it names, the one next to it, or
// the one with its debug ID.
func (r *Resolver) mapOf(ctx context.Context, projectID int64, f store.ArtifactFile) (lookup, error) {
	var urls []string
	if f.SourceMap != "" && !strings.HasPrefix(f.SourceMap, "data:") {
		urls = append(urls, resolveURL(f.URL, f.SourceMap))
	}
	urls = append(urls, f.URL+".map")
	maps, err := r.Store.BundleSourceMaps(ctx, f.BundleID, urls)
	if err != nil {
		return lookup{}, err
	}
	for _, u := range urls {
		for _, m := range maps {
			if m.URL == u {
				return lookup{status: event.SourceMapResolved, file: m, minified: f}, nil
			}
		}
	}
	if f.DebugID != "" {
		files, err := r.Store.ArtifactFilesByDebugID(ctx, projectID, []string{f.DebugID})
		if err != nil {
			return lookup{}, err
		}
		if l := pickMap(files); l.status == event.SourceMapResolved {
			l.minified = f
			return l, nil
		}
	}
	return lookup{status: event.SourceMapMissing}, nil
}

// load returns a parsed source map. A map that cannot be read is remembered as nil.
func (r *Resolver) load(ctx context.Context, f store.ArtifactFile) (*Map, event.SourceMapStatus, error) {
	key := mapKey{f.OrganizationID, f.SHA256}
	if m, ok := r.maps.get(key); ok {
		if m == nil {
			return nil, event.SourceMapInvalid, nil
		}
		return m, event.SourceMapResolved, nil
	}
	data, err := r.Blobs.Get(ctx, blob.FileKey(f.OrganizationID, f.SHA256))
	if errors.Is(err, blob.ErrNotFound) {
		r.Logger.Warn("an uploaded source map is missing from storage",
			slog.Int64("organization_id", f.OrganizationID), slog.String("sha256", f.SHA256))
		return nil, event.SourceMapMissing, nil
	}
	if err != nil {
		return nil, "", err
	}
	if data, err = artifact.Decompress(data); err == nil {
		var m *Map
		if m, err = Parse(data); err == nil {
			r.maps.put(key, m, f.Size)
			return m, event.SourceMapResolved, nil
		}
	}
	r.Logger.Debug("source map cannot be read", slog.String("url", f.URL), slog.Any("error", err))
	r.maps.put(key, nil, 1)
	return nil, event.SourceMapInvalid, nil
}

// loadScopes returns the functions of a minified file. One that cannot be read has none, and
// its frames keep the names they came with.
func (r *Resolver) loadScopes(ctx context.Context, f store.ArtifactFile) (scopes, error) {
	key := mapKey{f.OrganizationID, f.SHA256}
	if ss, ok := r.scopes.get(key); ok {
		return ss, nil
	}
	data, err := r.Blobs.Get(ctx, blob.FileKey(f.OrganizationID, f.SHA256))
	if errors.Is(err, blob.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ss := scopes{}
	if data, err = artifact.Decompress(data); err == nil {
		ss = findScopes(string(data))
	}
	r.scopes.put(key, ss, ss.weight())
	return ss, nil
}

func (r *Resolver) touch(ctx context.Context, used map[int64]bool) {
	now := r.now()
	var ids []int64
	r.mu.Lock()
	for id := range used {
		if now.Sub(r.touched[id]) >= touchInterval {
			r.touched[id] = now
			ids = append(ids, id)
		}
	}
	r.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	if err := r.Store.TouchArtifactBundles(ctx, ids, now); err != nil {
		r.Logger.Warn("record source map use", slog.Any("error", err))
	}
}

func markFailed(sts []*event.Stacktrace) {
	for _, st := range sts {
		for i, f := range st.Frames {
			if eligible(framePath(f)) {
				st.Frames[i].SourceMap = &event.FrameSourceMap{Status: event.SourceMapError}
			}
		}
	}
}

// mapFrame returns the frame as written, or a nil token and why it cannot be mapped.
func mapFrame(f event.Frame, m *Map, mapURL string) (event.Frame, *Token, event.SourceMapStatus) {
	if f.Lineno <= 0 || f.Colno <= 0 {
		return f, nil, event.SourceMapNoLocation
	}
	tok, ok := m.Lookup(f.Lineno-1, f.Colno-1)
	if !ok {
		return f, nil, event.SourceMapNoMapping
	}
	nf := f
	nf.AbsPath = resolveURL(mapURL, tok.Source)
	nf.Filename = displayPath(tok.Source)
	nf.Module = ""
	nf.Lineno, nf.Colno = tok.Line+1, tok.Column+1
	nf.PreContext, nf.ContextLine, nf.PostContext = sourceContext(tok.SourceLines(), tok.Line)
	if strings.Contains("/"+nf.Filename, "/node_modules/") {
		inApp := false
		nf.InApp = &inApp
	}
	nf.SourceMap = &event.FrameSourceMap{Status: event.SourceMapResolved, URL: mapURL}
	return nf, &tok, event.SourceMapResolved
}

func sourceContext(lines []string, line int) (pre []string, current string, post []string) {
	if line < 0 || line >= len(lines) {
		return nil, "", nil
	}
	for i := max(0, line-contextLines); i < line; i++ {
		pre = append(pre, truncate(lines[i]))
	}
	for i := line + 1; i < min(len(lines), line+1+contextLines); i++ {
		post = append(post, truncate(lines[i]))
	}
	return pre, truncate(lines[line]), post
}

func truncate(s string) string {
	if len(s) <= maxLineLength {
		return s
	}
	cut := maxLineLength
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

func framePath(f event.Frame) string {
	if f.AbsPath != "" {
		return f.AbsPath
	}
	return f.Filename
}

// eligible tells frames of files a build may have uploaded from those of the runtime and of
// installed packages, which never have source maps.
func eligible(p string) bool {
	if p == "" || strings.Contains(p, "/node_modules/") {
		return false
	}
	for _, prefix := range []string{"node:", "internal/", "<", "native", "[native code]"} {
		if strings.HasPrefix(p, prefix) {
			return false
		}
	}
	return true
}

// candidates are the URLs a file may have been uploaded as: as the frame gives it, without
// its query, and as ~/ paths from the whole path down to the file name, since uploads name
// files relative to where they are served.
func candidates(p string) []string {
	out := []string{p}
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
		out = append(out, p)
	}
	rest := p
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			rest = rest[j:]
		} else {
			rest = ""
		}
	}
	rest = strings.Trim(strings.TrimPrefix(rest, "~"), "/")
	if rest == "" {
		return out
	}
	segs := strings.Split(rest, "/")
	for i := range min(len(segs), maxSuffixes) {
		c := "~/" + strings.Join(segs[i:], "/")
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// resolveURL resolves rel against the URL or ~/ path of the file that refers to it.
func resolveURL(base, rel string) string {
	if rel == "" || strings.Contains(rel, "://") || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "~/") {
		return rel
	}
	var prefix, p string
	switch {
	case strings.HasPrefix(base, "~/"):
		prefix, p = "~", base[1:]
	case strings.Contains(base, "://"):
		i := strings.Index(base, "://") + 3
		if j := strings.Index(base[i:], "/"); j >= 0 {
			prefix, p = base[:i+j], base[i+j:]
		} else {
			prefix, p = base, "/"
		}
	default:
		return path.Join(path.Dir(base), rel)
	}
	return prefix + path.Join(path.Dir(p), rel)
}

// displayPath is a source's path as people know it in their project, without the scheme,
// host or webpack namespace a bundler put in front, or the ../ that lead out of the build
// directory.
func displayPath(src string) string {
	s := src
	if i := strings.Index(s, "://"); i >= 0 {
		scheme := s[:i]
		s = s[i+3:]
		if scheme != "file" {
			if j := strings.Index(s, "/"); j >= 0 {
				s = s[j+1:]
			} else {
				s = ""
			}
		}
	}
	s = strings.TrimPrefix(s, "~/")
	return strings.TrimPrefix(path.Clean("/"+s), "/")
}
