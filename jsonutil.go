package main

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// fieldNote is a comment on a JSON path of a request or response body.
type fieldNote struct {
	Path string `json:"path"`
	Type string `json:"type,omitempty"` // the type set by hand, else the body's
	Note string `json:"note,omitempty"`
}

// noteRow is a field of a JSON body with its comment while the notes column
// shows it. Key is the path the note is saved under before edits; Stale
// rows are notes on paths the body no longer holds. TypeSet marks a type
// the user typed, which is saved with the note.
type noteRow struct {
	Key     string
	Path    string
	Type    string
	Value   string
	Note    string
	Stale   bool
	TypeSet bool
}

// jsonField is a leaf of a JSON body, its path in dot form.
type jsonField struct {
	Path  string
	Type  string
	Value string
}

// jsonToken is one colored run of a JSON text, in bytes.
type jsonToken struct {
	Start, End int
	Kind       byte // 'k' object key, 's' string, 'n' number, 'l' true/false/null
}

const maxJSONFields = 500

// maxHighlightBytes is the largest body the highlighter styles, so a huge
// body still scrolls smoothly.
const maxHighlightBytes = 512 << 10

// scanJSON finds the runs a JSON highlighter colors. The text need not be
// valid JSON: strings, numbers and the literals are still found.
func scanJSON(s string) []jsonToken {
	var out []jsonToken
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == '"':
			start := i
			i++
			for i < len(s) {
				if s[i] == '\\' {
					i += 2
					continue
				}
				if s[i] == '"' {
					i++
					break
				}
				i++
			}
			if i > len(s) {
				i = len(s)
			}
			kind := byte('s')
			if j := skipJSONSpace(s, i); j < len(s) && s[j] == ':' {
				kind = 'k'
			}
			out = append(out, jsonToken{Start: start, End: i, Kind: kind})
		case c == '-' || (c >= '0' && c <= '9'):
			start := i
			i++
			for i < len(s) {
				d := s[i]
				if (d >= '0' && d <= '9') || d == '.' || d == 'e' || d == 'E' || d == '+' || d == '-' {
					i++
					continue
				}
				break
			}
			out = append(out, jsonToken{Start: start, End: i, Kind: 'n'})
		case c == 't' && strings.HasPrefix(s[i:], "true"):
			out = append(out, jsonToken{Start: i, End: i + 4, Kind: 'l'})
			i += 4
		case c == 'f' && strings.HasPrefix(s[i:], "false"):
			out = append(out, jsonToken{Start: i, End: i + 5, Kind: 'l'})
			i += 5
		case c == 'n' && strings.HasPrefix(s[i:], "null"):
			out = append(out, jsonToken{Start: i, End: i + 4, Kind: 'l'})
			i += 4
		default:
			_, size := utf8.DecodeRuneInString(s[i:])
			i += size
		}
	}
	return out
}

func skipJSONSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	return i
}

// jsonColor is the color of a token kind: keys, strings, numbers and the
// literals.
func jsonColor(kind byte) ui.Color {
	switch kind {
	case 'k':
		return blue
	case 's':
		return green
	case 'n':
		return orange
	default:
		return purple
	}
}

// jsonRanges is the tokens of a JSON text as TextRanges of an editable
// input, which counts runes.
func jsonRanges(s string, tokens []jsonToken) []ui.TextRange {
	out := make([]ui.TextRange, 0, len(tokens))
	bytePos, runePos := 0, 0
	for _, t := range tokens {
		if t.Start > bytePos {
			runePos += utf8.RuneCountInString(s[bytePos:t.Start])
		}
		start := runePos
		runePos += utf8.RuneCountInString(s[t.Start:t.End])
		out = append(out, ui.TextRange{Start: start, End: runePos, Color: jsonColor(t.Kind)})
		bytePos = t.End
	}
	return out
}

// jsonSpans is a JSON text as RichText spans, the rest of it in the text's
// own color.
func jsonSpans(s string, tokens []jsonToken) []ui.Span {
	var out []ui.Span
	last := 0
	flush := func(to int) {
		if to > last {
			out = append(out, ui.Span{Text: s[last:to], Color: textPrimary})
		}
	}
	for _, t := range tokens {
		flush(t.Start)
		out = append(out, ui.Span{Text: s[t.Start:t.End], Color: jsonColor(t.Kind)})
		last = t.End
	}
	flush(len(s))
	return out
}

// jsonHL caches the highlight of one JSON text until it changes, so a
// frame does not rescan a large body.
type jsonHL struct {
	src    string
	tokens []jsonToken
	ranges []ui.TextRange
	spans  []ui.Span
}

func (h *jsonHL) get(s string) (ranges []ui.TextRange, spans []ui.Span) {
	if h.src != s {
		h.src = s
		h.ranges, h.spans = nil, nil
		if len(s) <= maxHighlightBytes {
			h.tokens = scanJSON(s)
			h.ranges = jsonRanges(s, h.tokens)
			h.spans = jsonSpans(s, h.tokens)
		}
	}
	return h.ranges, h.spans
}

// jsonFields lists the leaves of a JSON body: objects joined by dots and
// arrays as [], as data.items[].name. An empty object or array is a leaf.
func jsonFields(data []byte) ([]jsonField, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var out []jsonField
	seen := map[string]bool{}
	add := func(path, typ, value string) {
		if len(out) >= maxJSONFields || path == "" || seen[path] {
			return
		}
		seen[path] = true
		out = append(out, jsonField{Path: path, Type: typ, Value: value})
	}
	var walk func(v any, path string)
	walk = func(v any, path string) {
		if len(out) >= maxJSONFields {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			if len(x) == 0 {
				add(path, "object", "{}")
				return
			}
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				child := k
				if path != "" {
					child = path + "." + k
				}
				walk(x[k], child)
			}
		case []any:
			if len(x) == 0 {
				add(path, "array", "[]")
				return
			}
			for _, item := range x {
				walk(item, path+"[]")
			}
		case string:
			add(path, "string", shortJSONText(x))
		case json.Number:
			add(path, "number", string(x))
		case bool:
			add(path, "boolean", strconv.FormatBool(x))
		case nil:
			add(path, "null", "null")
		}
	}
	walk(v, "")
	return out, nil
}

// shortJSONText quotes a string of a body for a field's example, cut short.
func shortJSONText(s string) string {
	q := strconv.Quote(s)
	if utf8.RuneCountInString(q) > 60 {
		r := []rune(q)
		return string(r[:59]) + "…"
	}
	return q
}

// mergeNoteRows joins extracted fields with saved notes. Notes on paths
// the body no longer holds come last, marked stale. A type set by hand
// replaces the body's type.
func mergeNoteRows(fields []jsonField, notes []fieldNote) []noteRow {
	byPath := make(map[string]fieldNote, len(notes))
	for _, n := range notes {
		byPath[n.Path] = n
	}
	rows := make([]noteRow, 0, len(fields)+len(notes))
	seen := make(map[string]bool, len(fields))
	for _, f := range fields {
		n := byPath[f.Path]
		row := noteRow{Key: f.Path, Path: f.Path, Type: f.Type, Value: f.Value, Note: n.Note}
		if n.Type != "" {
			row.Type, row.TypeSet = n.Type, true
		}
		rows = append(rows, row)
		seen[f.Path] = true
	}
	var stale []noteRow
	for _, n := range notes {
		if !seen[n.Path] {
			stale = append(stale, noteRow{
				Key: n.Path, Path: n.Path, Type: n.Type, Note: n.Note,
				Stale: true, TypeSet: n.Type != "",
			})
		}
	}
	sort.Slice(stale, func(i, j int) bool { return stale[i].Path < stale[j].Path })
	return append(rows, stale...)
}

// noteOf is the comment saved on a path.
func noteOf(notes []fieldNote, path string) string {
	for _, n := range notes {
		if n.Path == path {
			return n.Note
		}
	}
	return ""
}

// noteTypeOf is the type saved by hand on a path, or empty.
func noteTypeOf(notes []fieldNote, path string) string {
	for _, n := range notes {
		if n.Path == path {
			return n.Type
		}
	}
	return ""
}

// setNote saves a comment on a path, removing the note when it is empty.
func setNote(notes *[]fieldNote, path, note string) {
	for i := range *notes {
		if (*notes)[i].Path == path {
			if note == "" && (*notes)[i].Type == "" {
				*notes = append((*notes)[:i], (*notes)[i+1:]...)
			} else {
				(*notes)[i].Note = note
			}
			return
		}
	}
	if note != "" {
		*notes = append(*notes, fieldNote{Path: path, Note: note})
	}
}

// saveNote writes a row after an edit. Its note follows the path as the
// user edits it: the entry under the old path is replaced.
func (r *noteRow) saveNote(notes *[]fieldNote) {
	key := r.Key
	if key == "" {
		key = r.Path
	}
	deleteNote(notes, key)
	if r.Path != "" && (r.Note != "" || r.TypeSet) {
		entry := fieldNote{Path: r.Path, Note: r.Note}
		if r.TypeSet {
			entry.Type = r.Type
		}
		*notes = append(*notes, entry)
	}
	r.Key = r.Path
}

// deleteNote forgets the comment on a path.
func deleteNote(notes *[]fieldNote, path string) {
	for i := range *notes {
		if (*notes)[i].Path == path {
			*notes = append((*notes)[:i], (*notes)[i+1:]...)
			return
		}
	}
}

// sameNotes reports whether two lists of comments say the same thing.
func sameNotes(a, b []fieldNote) bool {
	if len(a) != len(b) {
		return false
	}
	for _, n := range a {
		if noteOf(b, n.Path) != n.Note || noteTypeOf(b, n.Path) != n.Type {
			return false
		}
	}
	return true
}

// fieldRows lists the fields of a JSON body with their comments: the
// fields it holds, then the notes it no longer holds.
func fieldRows(body string, notes []fieldNote) ([]jsonField, []noteRow) {
	fields, err := jsonFields([]byte(body))
	if err != nil {
		fields = nil
	}
	return fields, mergeNoteRows(fields, notes)
}

// refreshBodyNotes extracts the request body's fields and joins the notes.
func (a *app) refreshBodyNotes() {
	_, a.bodyNoteRows = fieldRows(a.body, a.bodyNotes)
	a.bodyNoteBody = a.body
}

// ensureBodyNotes extracts the body's fields once when the pane opens, or
// after the body changed while there were no rows to show.
func (a *app) ensureBodyNotes() {
	if a.bodyNoteRows == nil && a.body != a.bodyNoteBody {
		a.refreshBodyNotes()
	}
}

// refreshExampleNotes extracts the response example's fields and joins the
// notes.
func (a *app) refreshExampleNotes() {
	body := ""
	if a.example != nil {
		body = a.example.Body
	}
	_, a.respNoteRows = fieldRows(body, a.respNotes)
	a.exampleNoteBody = body
}

// ensureExampleNotes extracts the example's fields once when the pane
// opens, or after the example changed while there were no rows to show.
func (a *app) ensureExampleNotes() {
	body := ""
	if a.example != nil {
		body = a.example.Body
	}
	if a.respNoteRows == nil && body != a.exampleNoteBody {
		a.refreshExampleNotes()
	}
}
