// Package sourcemap reads source maps and maps frames of minified JavaScript back to the code
// that was written, using the files builds upload.
package sourcemap

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
)

// Map is a parsed source map. Positions are zero-based, as in the format.
type Map struct {
	sources  []string
	contents []*string
	names    []string
	// lines holds the segments of each generated line, by column.
	lines [][]segment
	// sections are the maps an index map is made of, by where they start.
	sections []section

	mu    sync.Mutex
	split map[int][]string
}

type segment struct {
	col, src, srcLine, srcCol, name int32
}

type section struct {
	line, col int
	m         *Map
}

// Token is where a generated position came from.
type Token struct {
	Source string
	Line   int
	Column int
	// Name is the original name of the identifier at the position, when the map has one.
	Name string

	m   *Map
	src int
}

// SourceLines returns the source the token is in, by line, when the map embeds it.
func (t Token) SourceLines() []string { return t.m.sourceLines(t.src) }

type rawMap struct {
	Version        int               `json:"version"`
	SourceRoot     string            `json:"sourceRoot"`
	Sources        []*string         `json:"sources"`
	SourcesContent []*string         `json:"sourcesContent"`
	Names          []string          `json:"names"`
	Mappings       string            `json:"mappings"`
	Sections       []json.RawMessage `json:"sections"`
}

var errVersion = errors.New("not a version 3 source map")

func Parse(data []byte) (*Map, error) {
	var raw rawMap
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("read source map: %w", err)
	}
	return fromRaw(raw, 0)
}

func fromRaw(raw rawMap, depth int) (*Map, error) {
	if raw.Version != 0 && raw.Version != 3 {
		return nil, errVersion
	}
	if len(raw.Sections) > 0 {
		return fromSections(raw.Sections, depth)
	}
	m := &Map{names: raw.Names, contents: raw.SourcesContent}
	for _, s := range raw.Sources {
		name := ""
		if s != nil {
			name = *s
		}
		if raw.SourceRoot != "" && !isAbsolute(name) {
			name = strings.TrimSuffix(raw.SourceRoot, "/") + "/" + name
		}
		m.sources = append(m.sources, name)
	}
	lines, err := decodeMappings(raw.Mappings, len(m.sources), len(m.names))
	if err != nil {
		return nil, err
	}
	m.lines = lines
	return m, nil
}

func fromSections(raws []json.RawMessage, depth int) (*Map, error) {
	if depth > 0 {
		return nil, errors.New("source map sections cannot have sections")
	}
	m := &Map{}
	for _, r := range raws {
		var s struct {
			Offset struct {
				Line   int `json:"line"`
				Column int `json:"column"`
			} `json:"offset"`
			Map *rawMap `json:"map"`
		}
		if err := json.Unmarshal(r, &s); err != nil {
			return nil, fmt.Errorf("read source map section: %w", err)
		}
		if s.Map == nil {
			return nil, errors.New("source map sections by URL are not supported")
		}
		sub, err := fromRaw(*s.Map, depth+1)
		if err != nil {
			return nil, err
		}
		m.sections = append(m.sections, section{line: s.Offset.Line, col: s.Offset.Column, m: sub})
	}
	slices.SortStableFunc(m.sections, func(a, b section) int {
		if a.line != b.line {
			return a.line - b.line
		}
		return a.col - b.col
	})
	return m, nil
}

func isAbsolute(s string) bool {
	return strings.HasPrefix(s, "/") || strings.Contains(s, "://")
}

// Lookup returns where the generated line and column came from: the nearest mapping at or
// before the column on that line.
func (m *Map) Lookup(line, col int) (Token, bool) {
	if len(m.sections) > 0 {
		i := len(m.sections) - 1
		for i >= 0 && (m.sections[i].line > line || m.sections[i].line == line && m.sections[i].col > col) {
			i--
		}
		if i < 0 {
			return Token{}, false
		}
		s := m.sections[i]
		if line == s.line {
			col -= s.col
		}
		return s.m.Lookup(line-s.line, col)
	}
	if line < 0 || line >= len(m.lines) || col < 0 {
		return Token{}, false
	}
	segs := m.lines[line]
	i, found := slices.BinarySearchFunc(segs, col, func(s segment, c int) int { return int(s.col) - c })
	if !found {
		i--
	}
	if i < 0 || segs[i].src < 0 {
		return Token{}, false
	}
	s := segs[i]
	t := Token{Source: m.sources[s.src], Line: int(s.srcLine), Column: int(s.srcCol), m: m, src: int(s.src)}
	if s.name >= 0 {
		t.Name = m.names[s.name]
	}
	return t, true
}

func (m *Map) sourceLines(src int) []string {
	if src >= len(m.contents) || m.contents[src] == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if lines, ok := m.split[src]; ok {
		return lines
	}
	if m.split == nil {
		m.split = map[int][]string{}
	}
	text := strings.ReplaceAll(*m.contents[src], "\r\n", "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	m.split[src] = lines
	return lines
}

var errMappings = errors.New("source map mappings are malformed")

// decodeMappings reads the mappings: lines split by ';', segments by ',', each segment one,
// four or five base64 VLQ numbers, relative to the previous segment's.
func decodeMappings(s string, sources, names int) ([][]segment, error) {
	var (
		lines                    [][]segment
		line                     []segment
		src, srcLine, srcCol, nm int32
		col                      int32
		fields                   [5]int32
	)
	sorted := true
	endLine := func() {
		if !sorted {
			slices.SortStableFunc(line, func(a, b segment) int { return int(a.col - b.col) })
		}
		lines = append(lines, line)
		line, col, sorted = nil, 0, true
	}
	for i := 0; i < len(s); {
		switch s[i] {
		case ';':
			endLine()
			i++
			continue
		case ',':
			i++
			continue
		}
		n := 0
		for i < len(s) && s[i] != ',' && s[i] != ';' {
			if n == len(fields) {
				return nil, errMappings
			}
			v, next, ok := decodeVLQ(s, i)
			if !ok {
				return nil, errMappings
			}
			fields[n], i = v, next
			n++
		}
		if n != 1 && n != 4 && n != 5 {
			return nil, errMappings
		}
		prev := col
		col += fields[0]
		if col < prev {
			sorted = false
		}
		seg := segment{col: col, src: -1, name: -1}
		if n >= 4 {
			src += fields[1]
			srcLine += fields[2]
			srcCol += fields[3]
			if src < 0 || int(src) >= sources || srcLine < 0 || srcCol < 0 {
				return nil, errMappings
			}
			seg.src, seg.srcLine, seg.srcCol = src, srcLine, srcCol
		}
		if n == 5 {
			nm += fields[4]
			if nm < 0 || int(nm) >= names {
				return nil, errMappings
			}
			seg.name = nm
		}
		if col < 0 {
			return nil, errMappings
		}
		line = append(line, seg)
	}
	endLine()
	return lines, nil
}

const base64Chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

var base64Values = func() (t [256]int8) {
	for i := range t {
		t[i] = -1
	}
	for i := range len(base64Chars) {
		t[base64Chars[i]] = int8(i)
	}
	return t
}()

// decodeVLQ reads one number: 5 bits a digit, least significant first, the 6th bit saying
// more follow; the lowest bit of the result is the sign.
func decodeVLQ(s string, i int) (int32, int, bool) {
	var v uint64
	for shift := uint(0); i < len(s); shift += 5 {
		if shift > 30 {
			return 0, i, false
		}
		d := base64Values[s[i]]
		if d < 0 {
			return 0, i, false
		}
		i++
		v |= uint64(d&31) << shift
		if d&32 == 0 {
			if v>>1 > math.MaxInt32 {
				return 0, i, false
			}
			n := int32(v >> 1) //nolint:gosec // checked against MaxInt32 above
			if v&1 == 1 {
				n = -n
			}
			return n, i, true
		}
	}
	return 0, i, false
}
