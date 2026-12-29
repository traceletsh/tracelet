// Package artifact takes uploads of built files and their source maps, in the format
// sentry-cli and the Sentry bundler plugins use: an archive sent in chunks, then assembled.
package artifact

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1" //nolint:gosec // sentry-cli names chunks and archives by SHA-1; it is not used for security
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"time"

	"github.com/tracelet-sh/tracelet/internal/blob"
	"github.com/tracelet-sh/tracelet/internal/store"
)

const (
	// ChunkSize is the largest part of an upload; sentry-cli splits archives into parts of it.
	ChunkSize = 8 << 20
	// ChunksPerRequest and MaxRequestSize bound one chunk upload request.
	ChunksPerRequest = 64
	MaxRequestSize   = 32 << 20
	// maxExpansion bounds the unpacked size of an archive against its packed size, so a small
	// upload cannot unpack into something huge.
	maxExpansion = 10
)

// Assembly states, as sentry-cli reads them.
const (
	StateOK       = "ok"
	StateNotFound = "not_found"
	StateError    = "error"
)

type Store interface {
	SaveUploadChunk(ctx context.Context, orgID int64, checksum string, size int64) error
	UploadChunkSizes(ctx context.Context, orgID int64, checksums []string) (map[string]int64, error)
	DeleteUploadChunks(ctx context.Context, orgID int64, checksums []string) error
	StoredBlobs(ctx context.Context, orgID int64, sums []string) (map[string]bool, error)
	ArtifactBundleByChecksum(ctx context.Context, orgID int64, checksum string) (store.ArtifactBundle, error)
	LinkArtifactBundle(ctx context.Context, bundleID int64, projectIDs []int64) error
	CreateArtifactBundle(ctx context.Context, n store.NewArtifactBundle) (store.ArtifactBundle, error)
}

type Service struct {
	Store  Store
	Blobs  blob.Store
	Logger *slog.Logger
	// MaxBundleSize limits one archive, before it is unpacked.
	MaxBundleSize int64
	// MaxFiles and MaxFileSize limit the files of one archive; MaxFileSize applies unpacked.
	MaxFiles    int
	MaxFileSize int64
	// TempDir holds archives while they are unpacked; empty means the system's.
	TempDir string
	// BusyWait is the first pause before storing an archive again whose files were being
	// deleted; 0 means a second.
	BusyWait time.Duration
}

// Error is a problem with an upload, which its uploader is told about.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

func uploadError(format string, args ...any) error {
	return &Error{Message: fmt.Sprintf(format, args...)}
}

var sha1Pattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// SaveChunk stores one part of an upload under the SHA-1 its uploader named it by, after
// checking the content has that SHA-1.
func (s *Service) SaveChunk(ctx context.Context, orgID int64, checksum string, data []byte) error {
	if !sha1Pattern.MatchString(checksum) {
		return uploadError("chunk name %q is not a SHA-1 checksum", checksum)
	}
	if len(data) > ChunkSize {
		return uploadError("chunk %s is larger than %d bytes", checksum, ChunkSize)
	}
	sum := sha1.Sum(data) //nolint:gosec // see the import
	if hex.EncodeToString(sum[:]) != checksum {
		return uploadError("chunk %s does not match its checksum", checksum)
	}
	if err := s.Blobs.Put(ctx, blob.ChunkKey(orgID, checksum), data); err != nil {
		return err
	}
	return s.Store.SaveUploadChunk(ctx, orgID, checksum, int64(len(data)))
}

type AssembleRequest struct {
	OrganizationID int64
	// Checksum is the SHA-1 of the whole archive, Chunks the SHA-1 of each part, in order.
	Checksum   string
	Chunks     []string
	ProjectIDs []int64
	// Release and Dist are what the uploader was told; the manifest's are used when empty.
	Release string
	Dist    string
	TokenID *int64
}

type AssembleResult struct {
	State   string
	Missing []string
	Detail  string
	Bundle  *store.ArtifactBundle
}

// Assemble puts an archive together from its chunks and records its files. It answers
// not_found with the chunks still to upload, and ok once the bundle is stored, including for
// an archive stored before. Problems with the upload come back as an error state; only
// failures of the server are returned as errors.
func (s *Service) Assemble(ctx context.Context, req AssembleRequest) (AssembleResult, error) {
	if !sha1Pattern.MatchString(req.Checksum) {
		return failed("checksum %q is not a SHA-1 checksum", req.Checksum), nil
	}
	for _, c := range req.Chunks {
		if !sha1Pattern.MatchString(c) {
			return failed("chunk %q is not a SHA-1 checksum", c), nil
		}
	}
	if len(req.ProjectIDs) == 0 {
		return failed("name at least one project to upload for"), nil
	}
	if b, err := s.Store.ArtifactBundleByChecksum(ctx, req.OrganizationID, req.Checksum); err == nil {
		return s.existing(ctx, b, req)
	} else if !errors.Is(err, store.ErrNotFound) {
		return AssembleResult{}, err
	}
	if len(req.Chunks) == 0 {
		return failed("the upload has no chunks"), nil
	}
	sizes, err := s.Store.UploadChunkSizes(ctx, req.OrganizationID, req.Chunks)
	if err != nil {
		return AssembleResult{}, err
	}
	var missing []string
	var total int64
	for _, c := range req.Chunks {
		n, ok := sizes[c]
		if !ok {
			missing = append(missing, c)
		}
		total += n
	}
	if len(missing) > 0 {
		return AssembleResult{State: StateNotFound, Missing: missing}, nil
	}
	if total > s.MaxBundleSize {
		return failed("the upload is %d bytes, more than the %d this server takes", total, s.MaxBundleSize), nil
	}

	archive, err := s.join(ctx, req)
	if lost, ok := errors.AsType[*lostChunk](err); ok {
		// Its bytes were deleted, as the janitor does to chunks left too long: the uploader sends
		// it again.
		if err := s.Store.DeleteUploadChunks(ctx, req.OrganizationID, []string{lost.checksum}); err != nil {
			return AssembleResult{}, err
		}
		return AssembleResult{State: StateNotFound, Missing: []string{lost.checksum}}, nil
	}
	if err != nil {
		return AssembleResult{}, err
	}
	defer func() { _ = archive.Close(); _ = os.Remove(archive.Name()) }()
	sum := sha1.New() //nolint:gosec // see the import
	if _, err := io.Copy(sum, io.NewSectionReader(archive, 0, total)); err != nil {
		return AssembleResult{}, err
	}
	if hex.EncodeToString(sum.Sum(nil)) != req.Checksum {
		return failed("the chunks do not add up to checksum %s", req.Checksum), nil
	}

	var b store.ArtifactBundle
	// A file the archive shares with a bundle deleted earlier may be on its way out of storage;
	// once it is gone, storing the archive again stores the file anew.
	for _, wait := range retryWaits(s.BusyWait) {
		if err := sleep(ctx, wait); err != nil {
			return AssembleResult{}, err
		}
		b, err = s.save(ctx, req, archive, total)
		if !errors.Is(err, store.ErrBlobUnavailable) {
			break
		}
		s.Logger.InfoContext(ctx, "a file of the upload is being deleted; storing it again", "checksum", req.Checksum)
	}
	if uploadErr, ok := errors.AsType[*Error](err); ok {
		return AssembleResult{State: StateError, Detail: uploadErr.Message}, nil
	}
	if errors.Is(err, store.ErrBlobUnavailable) {
		return failed("files of this upload are being deleted from storage; upload it again in a few minutes"), nil
	}
	if errors.Is(err, store.ErrConflict) {
		b, err = s.Store.ArtifactBundleByChecksum(ctx, req.OrganizationID, req.Checksum)
		if err != nil {
			return AssembleResult{}, err
		}
		return s.existing(ctx, b, req)
	}
	if err != nil {
		return AssembleResult{}, err
	}
	s.dropChunks(ctx, req.OrganizationID, req.Chunks)
	return AssembleResult{State: StateOK, Bundle: &b}, nil
}

// retryWaits are the pauses before each try of storing an archive: none before the first.
func retryWaits(base time.Duration) []time.Duration {
	if base == 0 {
		base = time.Second
	}
	return []time.Duration{0, base, 2 * base, 4 * base}
}

func sleep(ctx context.Context, d time.Duration) error {
	if d == 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// save stores the archive's files and records its bundle.
func (s *Service) save(ctx context.Context, req AssembleRequest, archive io.ReaderAt, total int64) (store.ArtifactBundle, error) {
	u, err := s.unpack(ctx, req.OrganizationID, archive, total)
	if err != nil {
		return store.ArtifactBundle{}, err
	}
	if req.Release != "" || req.Dist != "" {
		u.release, u.dist = req.Release, req.Dist
	}
	return s.Store.CreateArtifactBundle(ctx, store.NewArtifactBundle{
		OrganizationID: req.OrganizationID,
		Checksum:       req.Checksum,
		BundleID:       u.bundleID,
		Release:        u.release,
		Dist:           u.dist,
		Size:           total,
		TokenID:        req.TokenID,
		ProjectIDs:     req.ProjectIDs,
		Files:          u.files,
	})
}

func failed(format string, args ...any) AssembleResult {
	return AssembleResult{State: StateError, Detail: fmt.Sprintf(format, args...)}
}

// existing answers an upload of an archive the organization already has, which also makes
// it serve the projects named this time.
func (s *Service) existing(ctx context.Context, b store.ArtifactBundle, req AssembleRequest) (AssembleResult, error) {
	if err := s.Store.LinkArtifactBundle(ctx, b.ID, req.ProjectIDs); err != nil {
		return AssembleResult{}, err
	}
	s.dropChunks(ctx, req.OrganizationID, req.Chunks)
	return AssembleResult{State: StateOK, Bundle: &b}, nil
}

// dropChunks deletes parts no longer needed. A failure only leaves them for the janitor.
func (s *Service) dropChunks(ctx context.Context, orgID int64, chunks []string) {
	keys := make([]string, len(chunks))
	for i, c := range chunks {
		keys[i] = blob.ChunkKey(orgID, c)
	}
	if err := s.Store.DeleteUploadChunks(ctx, orgID, chunks); err != nil {
		s.Logger.WarnContext(ctx, "deleting upload chunks failed", "error", err)
		return
	}
	if err := s.Blobs.Delete(ctx, keys...); err != nil {
		s.Logger.WarnContext(ctx, "deleting upload chunks failed", "error", err)
	}
}

// join writes the chunks, in order, to a temporary file, which zip needs to read the archive.
func (s *Service) join(ctx context.Context, req AssembleRequest) (*os.File, error) {
	f, err := os.CreateTemp(s.TempDir, "tracelet-upload-*.zip")
	if err != nil {
		return nil, err
	}
	for _, c := range req.Chunks {
		data, err := s.Blobs.Get(ctx, blob.ChunkKey(req.OrganizationID, c))
		if err == nil {
			_, err = f.Write(data)
		}
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			if errors.Is(err, blob.ErrNotFound) {
				return nil, &lostChunk{checksum: c}
			}
			return nil, fmt.Errorf("chunk %s: %w", c, err)
		}
	}
	return f, nil
}

// lostChunk is a chunk recorded as uploaded whose bytes are gone.
type lostChunk struct{ checksum string }

func (e *lostChunk) Error() string { return "chunk " + e.checksum + " is not stored" }

type unpacked struct {
	files                   []store.NewArtifactFile
	release, dist, bundleID string
}

// unpack stores each file the manifest lists that the organization does not have yet, and
// describes them all, with the manifest's release, dist and bundle ID. Problems with the
// archive are returned as *Error.
func (s *Service) unpack(ctx context.Context, orgID int64, archive io.ReaderAt, size int64) (unpacked, error) {
	zr, err := zip.NewReader(archive, size)
	if err != nil {
		return unpacked{}, uploadError("the upload is not a zip archive: %v", err)
	}
	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		entries[f.Name] = f
	}
	budget := size * maxExpansion
	mf, ok := entries["manifest.json"]
	if !ok {
		return unpacked{}, uploadError("the archive has no manifest.json")
	}
	data, err := readEntry(mf, min(budget, maxManifestSize))
	if err != nil {
		return unpacked{}, err
	}
	budget -= int64(len(data))
	m, err := parseManifest(data)
	if err != nil {
		return unpacked{}, &Error{Message: err.Error()}
	}

	// Hash every file first and read again only those the organization lacks, so one file at a
	// time is held in memory.
	if s.MaxFiles > 0 && len(m.Files) > s.MaxFiles {
		return unpacked{}, uploadError("the archive has %d files, more than the %d this server takes", len(m.Files), s.MaxFiles)
	}
	u := unpacked{release: m.Release, dist: m.Dist, bundleID: NormalizeDebugID(m.DebugID)}
	sums := make([]string, 0, len(m.Files))
	for path, info := range m.Files {
		e, ok := entries[path]
		if !ok {
			return unpacked{}, uploadError("manifest.json lists %s, which the archive does not have", path)
		}
		if info.URL == "" {
			return unpacked{}, uploadError("manifest.json gives %s no url", path)
		}
		limit := budget
		if s.MaxFileSize > 0 {
			if e.UncompressedSize64 > uint64(s.MaxFileSize) {
				return unpacked{}, uploadError("%s is larger than the %d bytes this server takes for one file", path, s.MaxFileSize)
			}
			limit = min(limit, s.MaxFileSize)
		}
		raw, err := readEntry(e, limit)
		if err != nil {
			return unpacked{}, err
		}
		budget -= int64(len(raw))
		sum := sha256.Sum256(raw)
		u.files = append(u.files, store.NewArtifactFile{
			Path:      path,
			URL:       info.URL,
			Type:      info.Type,
			DebugID:   NormalizeDebugID(info.header("debug-id")),
			SourceMap: info.header("sourcemap"),
			SHA256:    hex.EncodeToString(sum[:]),
			Size:      int64(len(raw)),
		})
		sums = append(sums, u.files[len(u.files)-1].SHA256)
	}
	have, err := s.Store.StoredBlobs(ctx, orgID, sums)
	if err != nil {
		return unpacked{}, err
	}
	for i := range u.files {
		f := &u.files[i]
		if have[f.SHA256] {
			continue
		}
		raw, err := readEntry(entries[f.Path], f.Size)
		if err != nil {
			return unpacked{}, err
		}
		gz, err := compress(raw)
		if err != nil {
			return unpacked{}, err
		}
		if err := s.Blobs.Put(ctx, blob.FileKey(orgID, f.SHA256), gz); err != nil {
			return unpacked{}, err
		}
		f.StoredSize = int64(len(gz))
		have[f.SHA256] = true
	}
	return u, nil
}

// readEntry reads a file of the archive, refusing more than limit bytes.
func readEntry(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, uploadError("%s in the archive cannot be read: %v", f.Name, err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, uploadError("%s in the archive cannot be read: %v", f.Name, err)
	}
	if int64(len(data)) > limit {
		return nil, uploadError("the archive unpacks to more than this server takes")
	}
	return data, nil
}

func compress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decompress returns a stored file's bytes as they were uploaded.
func Decompress(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer func() { _ = zr.Close() }()
	return io.ReadAll(zr)
}
