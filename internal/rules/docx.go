// Package rules turns the league constitution (.docx) into markdown text.
package rules

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// wordNS is the WordprocessingML namespace of the w: elements in word/document.xml.
const wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

const documentPart = "word/document.xml"

// ExtractText reads the .docx at path and returns its paragraphs as markdown,
// with Word headings as # headings. Paragraphs are separated by a blank line,
// empty paragraphs are dropped, and the result ends in a newline unless empty.
// Errors name path; a corrupt file is an error, never a panic.
func ExtractText(path string) (string, error) {
	text, err := readDocument(path)
	if err != nil {
		return "", fmt.Errorf("rules: %s: %w", path, err)
	}
	return text, nil
}

func readDocument(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.Name != documentPart {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", fmt.Errorf("%s: %w", documentPart, err)
		}
		defer rc.Close()
		text, err := markdown(rc)
		if err != nil {
			return "", fmt.Errorf("%s: %w", documentPart, err)
		}
		return text, nil
	}
	return "", errors.New("no " + documentPart + " (not a Word document?)")
}

// markdown streams document.xml and renders each w:p as one markdown block.
func markdown(r io.Reader) (string, error) {
	dec := xml.NewDecoder(r)
	var (
		blocks  []string
		para    strings.Builder
		heading int  // # count for the current paragraph, 0 for body text
		inText  bool // inside a w:t
	)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != wordNS {
				continue
			}
			switch t.Name.Local {
			case "p":
				para.Reset()
				heading = 0
			case "pStyle":
				heading = headingLevel(attr(t, "val"))
			case "t":
				inText = true
			case "tab":
				para.WriteByte('\t')
			case "br":
				para.WriteByte('\n')
			}
		case xml.EndElement:
			if t.Name.Space != wordNS {
				continue
			}
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				text := strings.TrimSpace(para.String())
				if text == "" {
					continue
				}
				if heading > 0 {
					text = strings.Repeat("#", heading) + " " + text
				}
				blocks = append(blocks, text)
			}
		case xml.CharData:
			if inText {
				para.Write(t)
			}
		}
	}
	if len(blocks) == 0 {
		return "", nil
	}
	return strings.Join(blocks, "\n\n") + "\n", nil
}

// headingLevel maps a paragraph style ID to a markdown heading level:
// Heading1..Heading9 -> 1..9, Title -> 1, anything else -> 0 (body text).
func headingLevel(style string) int {
	if style == "Title" {
		return 1
	}
	n, ok := strings.CutPrefix(style, "Heading")
	if !ok {
		return 0
	}
	level, err := strconv.Atoi(n)
	if err != nil || level < 1 || level > 9 {
		return 0
	}
	return level
}

// attr returns the w:-namespaced attribute local of e, or "".
func attr(e xml.StartElement, local string) string {
	for _, a := range e.Attr {
		if a.Name.Space == wordNS && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}
