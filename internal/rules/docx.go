// Package rules turns the league constitution (.docx) into markdown text.
package rules

import "errors"

// ExtractText reads the .docx at path and returns its paragraphs as markdown,
// with Word headings as # headings.
func ExtractText(path string) (string, error) {
	return "", errors.New("not implemented")
}
