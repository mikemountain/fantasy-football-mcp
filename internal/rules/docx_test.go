package rules

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const wNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

// docXML wraps body in a minimal word/document.xml.
func docXML(body string) string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="` + wNS + `"><w:body>` + body + `</w:body></w:document>`
}

// para is one paragraph with an optional style; runs are the raw run XML inside it.
func para(style string, runs ...string) string {
	var b strings.Builder
	b.WriteString("<w:p>")
	if style != "" {
		b.WriteString(`<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`)
	}
	for _, r := range runs {
		b.WriteString(r)
	}
	b.WriteString("</w:p>")
	return b.String()
}

// run is a plain text run; xml:space="preserve" keeps edge spaces, as Word writes them.
func run(text string) string {
	return `<w:r><w:t xml:space="preserve">` + text + `</w:t></w:r>`
}

// zipBytes builds a zip archive in memory from name -> contents.
func zipBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// writeFile writes data to a fresh temp file and returns its path.
func writeFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.docx")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// writeDocx writes a docx whose word/document.xml holds body.
func writeDocx(t *testing.T, body string) string {
	t.Helper()
	return writeFile(t, zipBytes(t, map[string]string{"word/document.xml": docXML(body)}))
}

func extract(t *testing.T, path string) string {
	t.Helper()
	got, err := ExtractText(path)
	if err != nil {
		t.Fatalf("ExtractText: %v", err)
	}
	return got
}

// Headings keep their level, split runs join without extra spaces, empty paragraphs
// are dropped and hyperlink text is kept.
func TestExtractTextHeadingsAndParagraphs(t *testing.T) {
	path := writeDocx(t,
		para("Heading1", run("Article I — Membership"))+
			para("", run("The league has "), `<w:r><w:rPr><w:b/></w:rPr><w:t>twelve</w:t></w:r>`, run(" teams."))+
			`<w:p/>`+
			para("Heading2", run("Section 1.1 Dues"))+
			para("", run("Entry is $100."))+
			para("", run("See "), `<w:hyperlink><w:r><w:t>the rules page</w:t></w:r></w:hyperlink>`, run(".")),
	)

	want := "# Article I — Membership\n\n" +
		"The league has twelve teams.\n\n" +
		"## Section 1.1 Dues\n\n" +
		"Entry is $100.\n\n" +
		"See the rules page.\n"
	if got := extract(t, path); got != want {
		t.Errorf("ExtractText =\n%q\nwant\n%q", got, want)
	}
}

func TestExtractTextParagraphStyles(t *testing.T) {
	tests := []struct {
		name, style, want string
	}{
		{"heading 1", "Heading1", "# A\n"},
		{"heading 2", "Heading2", "## A\n"},
		{"heading 3", "Heading3", "### A\n"},
		{"title", "Title", "# A\n"},
		{"normal", "Normal", "A\n"},
		{"no style", "", "A\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeDocx(t, para(tt.style, run("A")))
			if got := extract(t, path); got != tt.want {
				t.Errorf("ExtractText = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractTextTabsAndBreaks(t *testing.T) {
	path := writeDocx(t, para("", `<w:r><w:t>Week</w:t><w:tab/><w:t>1</w:t><w:br/><w:t>Next</w:t></w:r>`))

	if got, want := extract(t, path), "Week\t1\nNext\n"; got != want {
		t.Errorf("ExtractText = %q, want %q", got, want)
	}
}

// textBox is a run holding a VML text box whose content is paragraphs, as Word
// writes a floating text box: its w:p elements sit inside the outer w:p.
func textBox(paragraphs string) string {
	return `<w:r><w:pict><v:shape xmlns:v="urn:schemas-microsoft-com:vml"><v:textbox>` +
		`<w:txbxContent>` + paragraphs + `</w:txbxContent></v:textbox></v:shape></w:pict></w:r>`
}

// A text box inside a paragraph neither erases the text and heading level before
// it nor repeats its own text. The outer paragraph comes first, then the text box.
func TestExtractTextTextBox(t *testing.T) {
	path := writeDocx(t,
		para("Heading2", run("Keepers"), textBox(para("", run("Max 2 per team."))), run(" and deadlines"))+
			para("", run("Next paragraph.")),
	)

	want := "## Keepers and deadlines\n\n" +
		"Max 2 per team.\n\n" +
		"Next paragraph.\n"
	if got := extract(t, path); got != want {
		t.Errorf("ExtractText =\n%q\nwant\n%q", got, want)
	}
}

func TestExtractTextEmptyBody(t *testing.T) {
	path := writeFile(t, zipBytes(t, map[string]string{
		"word/document.xml": `<w:document xmlns:w="` + wNS + `"><w:body/></w:document>`,
	}))

	if got := extract(t, path); got != "" {
		t.Errorf("ExtractText = %q, want empty", got)
	}
}

// Corrupt or missing files return an error naming the path, never a panic.
func TestExtractTextErrors(t *testing.T) {
	valid := zipBytes(t, map[string]string{"word/document.xml": docXML(para("", run("Hello")))})

	tests := []struct {
		name  string
		path  func(t *testing.T) string
		check func(t *testing.T, err error)
	}{
		{
			name: "missing file",
			path: func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing.docx") },
			check: func(t *testing.T, err error) {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("err = %v, want fs.ErrNotExist", err)
				}
			},
		},
		{
			name: "not a zip",
			path: func(t *testing.T) string { return writeFile(t, []byte("not a docx")) },
			check: func(t *testing.T, err error) {
				if !errors.Is(err, zip.ErrFormat) {
					t.Errorf("err = %v, want zip.ErrFormat", err)
				}
			},
		},
		{
			name: "no document.xml",
			path: func(t *testing.T) string {
				return writeFile(t, zipBytes(t, map[string]string{"[Content_Types].xml": "<Types/>"}))
			},
			check: func(t *testing.T, err error) {
				if !strings.Contains(err.Error(), "word/document.xml") {
					t.Errorf("err = %v, want it to mention word/document.xml", err)
				}
			},
		},
		{
			name: "malformed xml",
			path: func(t *testing.T) string {
				return writeFile(t, zipBytes(t, map[string]string{
					"word/document.xml": `<w:document xmlns:w="` + wNS + `"><w:body><w:p><w:r><w:t>cut`,
				}))
			},
		},
		{
			name: "truncated zip",
			path: func(t *testing.T) string { return writeFile(t, valid[:len(valid)/2]) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.path(t)
			got, err := ExtractText(path)
			if err == nil {
				t.Fatalf("ExtractText = %q, nil; want an error", got)
			}
			if got != "" {
				t.Errorf("text = %q alongside error, want empty", got)
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("err = %v, want it to name %s", err, path)
			}
			if tt.check != nil {
				tt.check(t, err)
			}
		})
	}
}
