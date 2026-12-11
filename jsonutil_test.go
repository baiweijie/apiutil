package main

import (
	"strings"
	"testing"
)

func TestScanJSON(t *testing.T) {
	s := `{"name": "x", "n": -1.5e3, "ok": true, "no": null}`
	tokens := scanJSON(s)
	if len(tokens) != 8 {
		t.Fatalf("tokens: %+v", tokens)
	}
	want := []struct {
		kind byte
		text string
	}{
		{'k', `"name"`}, {'s', `"x"`}, {'k', `"n"`}, {'n', `-1.5e3`},
		{'k', `"ok"`}, {'l', `true`}, {'k', `"no"`}, {'l', `null`},
	}
	for i, w := range want {
		got := tokens[i]
		if got.Kind != w.kind || s[got.Start:got.End] != w.text {
			t.Errorf("token %d: %+v %q, want %c %q", i, got, s[got.Start:got.End], w.kind, w.text)
		}
	}

	// Text need not be valid JSON: bare words are skipped, quotes still work.
	loose := `name: foo "bar"`
	tokens = scanJSON(loose)
	if len(tokens) != 1 || tokens[0].Kind != 's' || loose[tokens[0].Start:tokens[0].End] != `"bar"` {
		t.Fatalf("tokens: %+v", tokens)
	}
}

// Ranges and spans count runes, so a body with CJK text lines up.
func TestJSONHighlightRanges(t *testing.T) {
	s := `{"名":"值"}`
	tokens := scanJSON(s)
	ranges := jsonRanges(s, tokens)
	if len(ranges) != 2 {
		t.Fatalf("ranges: %+v", ranges)
	}
	runes := []rune(s)
	key := string(runes[ranges[0].Start:ranges[0].End])
	val := string(runes[ranges[1].Start:ranges[1].End])
	if key != `"名"` || val != `"值"` {
		t.Errorf("ranges point at %q and %q", key, val)
	}
	if ranges[0].Color != jsonColor('k') || ranges[1].Color != jsonColor('s') {
		t.Errorf("ranges colors: %+v", ranges)
	}

	spans := jsonSpans(s, tokens)
	var joined strings.Builder
	for _, sp := range spans {
		joined.WriteString(sp.Text)
	}
	if joined.String() != s {
		t.Errorf("spans join to %q", joined.String())
	}
}

func TestJSONFields(t *testing.T) {
	body := `{
		"data": {"items": [{"name": "a"}, {"name": "b", "id": 1}]},
		"empty": {}, "list": [], "n": 1.5, "s": "x", "b": true, "z": null
	}`
	fields, err := jsonFields([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]jsonField{}
	for _, f := range fields {
		got[f.Path] = f
	}
	want := map[string][2]string{
		"b": {"boolean", "true"}, "data.items[].id": {"number", "1"},
		"data.items[].name": {"string", `"a"`}, "empty": {"object", "{}"},
		"list": {"array", "[]"}, "n": {"number", "1.5"}, "s": {"string", `"x"`},
		"z": {"null", "null"},
	}
	for path, tv := range want {
		f, ok := got[path]
		if !ok {
			t.Errorf("missing field %q", path)
			continue
		}
		if f.Type != tv[0] || f.Value != tv[1] {
			t.Errorf("field %q: %+v", path, f)
		}
	}
	if len(fields) != len(want) {
		t.Errorf("fields: %+v", fields)
	}

	if _, err := jsonFields([]byte(`{nope`)); err == nil {
		t.Error("invalid JSON should fail")
	}
	if got, err := jsonFields(nil); err == nil || len(got) != 0 {
		t.Errorf("empty body: %v %+v", err, got)
	}
}

func TestNoteHelpers(t *testing.T) {
	notes := []fieldNote{{Path: "a.b", Note: "甲的注释"}}
	setNote(&notes, "c", "丙")
	setNote(&notes, "a.b", "改了")
	if noteOf(notes, "a.b") != "改了" || noteOf(notes, "c") != "丙" {
		t.Fatalf("notes: %+v", notes)
	}
	setNote(&notes, "c", "")
	if noteOf(notes, "c") != "" || len(notes) != 1 {
		t.Errorf("cleared note remains: %+v", notes)
	}
	if !sameNotes(notes, []fieldNote{{Path: "a.b", Note: "改了"}}) {
		t.Error("same notes compare unequal")
	}
	if sameNotes(notes, nil) {
		t.Error("different notes compare equal")
	}
	if sameNotes(notes, []fieldNote{{Path: "a.b", Type: "string", Note: "改了"}}) {
		t.Error("a type set by hand should be a difference")
	}

	fields, rows := fieldRows(`{"a": {"b": 1}}`, append(notes, fieldNote{Path: "gone", Note: "旧"}))
	if len(fields) != 1 || len(rows) != 2 {
		t.Fatalf("fields %+v rows %+v", fields, rows)
	}
	if rows[0].Path != "a.b" || rows[1].Path != "gone" || !rows[1].Stale {
		t.Errorf("stale notes should come last: %+v", rows)
	}

	// A body that is not JSON keeps the comments as stale rows.
	_, rows = fieldRows("not json", notes)
	if len(rows) != 1 || !rows[0].Stale {
		t.Errorf("rows of a non-JSON body: %+v", rows)
	}
}

// A type set by hand replaces the body's, and a row edit follows its path.
func TestNoteTypeAndSave(t *testing.T) {
	notes := []fieldNote{{Path: "id", Type: "integer", Note: "编号"}}
	_, rows := fieldRows(`{"id": 42}`, notes)
	if len(rows) != 1 || rows[0].Type != "integer" || !rows[0].TypeSet {
		t.Fatalf("rows: %+v", rows)
	}
	if rows[0].Key != "id" || rows[0].Note != "编号" {
		t.Errorf("row: %+v", rows[0])
	}

	r := rows[0]
	r.Note = "主键"
	r.saveNote(&notes)
	if len(notes) != 1 || notes[0].Path != "id" || notes[0].Type != "integer" || notes[0].Note != "主键" {
		t.Errorf("note after editing: %+v", notes)
	}

	r.Path = "data.id"
	r.saveNote(&notes)
	if len(notes) != 1 || notes[0].Path != "data.id" || notes[0].Note != "主键" || notes[0].Type != "integer" {
		t.Errorf("note after renaming: %+v", notes)
	}
	if r.Key != "data.id" {
		t.Errorf("row key: %q", r.Key)
	}

	// Clearing the note keeps the hand-set type; clearing both removes it.
	r.Note = ""
	r.saveNote(&notes)
	if len(notes) != 1 || notes[0].Type != "integer" {
		t.Errorf("type without a note: %+v", notes)
	}
	r.TypeSet, r.Type = false, ""
	r.saveNote(&notes)
	if len(notes) != 0 {
		t.Errorf("note not removed: %+v", notes)
	}
	deleteNote(&notes, "missing")
}

func TestJSONHighlightCache(t *testing.T) {
	var h jsonHL
	r1, s1 := h.get(`{"a": 1}`)
	r2, s2 := h.get(`{"a": 1}`)
	if len(r1) == 0 || len(r1) != len(r2) || len(s1) != len(s2) {
		t.Fatalf("cache: %d %d %d %d", len(r1), len(r2), len(s1), len(s2))
	}
	if &r1[0] != &r2[0] {
		t.Error("the highlight was rescanned")
	}

	var big jsonHL
	if ranges, spans := big.get(strings.Repeat("a", maxHighlightBytes+1)); ranges != nil || spans != nil {
		t.Error("a huge body should not be highlighted")
	}
}

// The generated document lists fields with their comments and masks
// sensitive examples.
func TestFieldsSection(t *testing.T) {
	var b strings.Builder
	fieldsSection(&b, "请求体字段", `{"token": "abc", "name": "n"}`, []fieldNote{
		{Path: "token", Note: "访问令牌"},
		{Path: "gone", Note: "旧字段"},
	})
	md := b.String()
	for _, want := range []string{"## 请求体字段", "| token |", "访问令牌", "| gone |", "旧字段"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q: %s", want, md)
		}
	}
	if strings.Contains(md, "abc") || !strings.Contains(md, masked) {
		t.Errorf("sensitive example not masked: %s", md)
	}

	b.Reset()
	fieldsSection(&b, "响应字段", `{"a": 1}`, nil)
	if !strings.Contains(b.String(), "| a |") {
		t.Errorf("fields without notes: %s", b.String())
	}

	b.Reset()
	fieldsSection(&b, "空", "not json", nil)
	if b.Len() != 0 {
		t.Errorf("nothing to list: %s", b.String())
	}
}

func TestMCPFieldNotes(t *testing.T) {
	notes := fieldNotes([]ifaceField{
		{Path: " a.b ", Note: "甲"}, {Path: " "}, {Path: "c", Type: " string ", Note: ""},
	})
	if len(notes) != 2 || notes[0].Path != "a.b" || notes[1].Path != "c" || notes[1].Type != "string" {
		t.Errorf("notes: %+v", notes)
	}
	entries := noteEntries(`{"a": 1}`, []fieldNote{
		{Path: "a", Type: "integer", Note: "甲"},
		{Path: "gone", Type: "string", Note: "旧"},
	})
	if len(entries) != 2 {
		t.Fatalf("entries: %+v", entries)
	}
	if entries[0]["note"] != "甲" || entries[0]["stale"] != false || entries[0]["type"] != "integer" {
		t.Errorf("live entry: %+v", entries[0])
	}
	if entries[1]["stale"] != true || entries[1]["type"] != "string" {
		t.Errorf("stale entry: %+v", entries[1])
	}
}
