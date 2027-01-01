package knowledge

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestLoad(t *testing.T) {
	long := strings.Repeat("ă", 900)
	chunks, err := load(fstest.MapFS{
		"giao-hang.md": {Data: []byte("\ufeff# Giao hàng\r\nLời dẫn\r\n## Phí\r\n\r\n- nội thành\r\n### Chi tiết\r\n30k\r\n## Trống\r\n\r\n## Dài\r\n" +
			long + "\r\n\r\n" + long + "\r\n\r\nhết\r\n")},
		"notes.txt": {Data: []byte("not a document")},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Chunk{
		{ID: "giao-hang#1", Title: "Giao hàng", Heading: "Phí", Body: "- nội thành\n### Chi tiết\n30k"},
		{ID: "giao-hang#2", Title: "Giao hàng", Heading: "Dài", Body: long},
		{ID: "giao-hang#3", Title: "Giao hàng", Heading: "Dài", Body: long + "\n\nhết"},
	}
	if !slices.Equal(chunks, want) {
		t.Fatalf("got %+q", chunks)
	}
}

func TestLoadRejects(t *testing.T) {
	for name, files := range map[string]fstest.MapFS{
		"no documents": {},
		"no title":     {"a.md": {Data: []byte("## Mục\nnội dung")}},
	} {
		if _, err := load(files); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestHasAccents(t *testing.T) {
	for text, want := range map[string]bool{
		"phí giao":     true,
		"phi\u0301":    true, // a combining mark
		"đi tỉnh":      true,
		"ship bao lau": false,
		"can I return it? \u201cok\u201d \u2764\ufe0f": false, // typographic quotes and emoji are not accents
	} {
		if got := hasAccents(text); got != want {
			t.Errorf("%q: got %v", text, got)
		}
	}
}

func TestInterleave(t *testing.T) {
	a, b, c, d := Chunk{ID: "a"}, Chunk{ID: "b"}, Chunk{ID: "c"}, Chunk{ID: "d"}
	if got, want := interleave(3, []Chunk{a, b, c}, []Chunk{a, d}), []Chunk{a, b, d}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if got, want := interleave(5, nil, []Chunk{c, d}), []Chunk{c, d}; !slices.Equal(got, want) {
		t.Errorf("one side empty: %v", got)
	}
}
