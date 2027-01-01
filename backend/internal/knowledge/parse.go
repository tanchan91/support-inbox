package knowledge

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"
)

// maxBodyRunes is the length above which a section is split between paragraphs. A single
// longer paragraph stays whole.
const maxBodyRunes = 1500

// load reads every Markdown file at the root of files.
func load(files fs.FS) ([]Chunk, error) {
	names, err := fs.Glob(files, "*.md")
	if err != nil {
		return nil, err
	}
	// Sync deletes what it does not find, so an empty or wrong directory must not pass.
	if len(names) == 0 {
		return nil, errors.New("no Markdown files")
	}
	var chunks []Chunk
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		parsed, err := parse(strings.TrimSuffix(path.Base(name), ".md"), string(data))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		chunks = append(chunks, parsed...)
	}
	return chunks, nil
}

// parse splits one document into chunks numbered from 1. Text before the first section
// belongs to no chunk.
func parse(name, text string) ([]Chunk, error) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	first, rest, _ := strings.Cut(text, "\n")
	title, ok := strings.CutPrefix(first, "# ")
	if !ok {
		return nil, errors.New(`first line must be "# Title"`)
	}
	title = strings.TrimSpace(title)

	var chunks []Chunk
	var heading string
	var lines []string
	flush := func() {
		if heading == "" {
			return
		}
		for _, body := range split(strings.Join(lines, "\n")) {
			chunks = append(chunks, Chunk{
				ID: fmt.Sprintf("%s#%d", name, len(chunks)+1), Title: title, Heading: heading, Body: body,
			})
		}
	}
	for line := range strings.SplitSeq(rest, "\n") {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			flush()
			heading, lines = strings.TrimSpace(h), nil
			continue
		}
		lines = append(lines, line)
	}
	flush()
	return chunks, nil
}

// split packs whole paragraphs into parts of at most maxBodyRunes.
func split(section string) []string {
	var parts []string
	var part string
	for paragraph := range strings.SplitSeq(section, "\n\n") {
		// Only blank lines are trimmed at the start, so list indentation survives.
		paragraph = strings.TrimRight(strings.TrimLeft(paragraph, "\n"), " \t\n")
		if paragraph == "" {
			continue
		}
		switch {
		case part == "":
			part = paragraph
		case utf8.RuneCountInString(part)+2+utf8.RuneCountInString(paragraph) <= maxBodyRunes:
			part += "\n\n" + paragraph
		default:
			parts = append(parts, part)
			part = paragraph
		}
	}
	if part != "" {
		parts = append(parts, part)
	}
	return parts
}
