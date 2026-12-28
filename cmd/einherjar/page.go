package main

import (
	"bytes"
	_ "embed"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/iRavenIO/brokkr/bundle"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
)

//go:embed page.html
var pageText string

var pageForm = template.Must(template.New("page").Funcs(template.FuncMap{"one": printable, "text": shownText}).Parse(pageText))

// pageStart is how each page begins. So a page takes the place of an earlier one and of no other file.
const pageStart = "<!doctype html>\n<!-- einherjar show -->\n"

// shownText is a text of several lines with each character that is not seen shown by its number. The two joiners stay, since
// Persian and other scripts are written with them.
func shownText(s string) string {
	var out strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\n\t\u200c\u200d", r) {
			out.WriteRune(r)
		} else {
			out.WriteString(printable(string(r)))
		}
	}
	return out.String()
}

const codeExists = "target_exists"

// page is what the one page for a person holds.
type page struct {
	Name, Chosen  string
	Size          int
	PersonLeftOut string
	Values        []value
	Skills        []skillFacts
	NotRead       string
	Layers        []pageLayer
}

type pageLayer struct {
	Source layers.Source
	Digest string
	Text   string
}

// writePage writes the page to a file that only the person may read.
func (c *call) writePage(path string, merged *layers.Merged, facts []skillFacts) error {
	content := page{Name: merged.Profile, Chosen: c.how(), Size: merged.Bytes, Skills: facts, NotRead: notRead}
	if c.noPerson {
		content.PersonLeftOut = leftOut
	}
	list, err := c.values(merged)
	if err != nil {
		return err
	}
	for _, v := range list {
		if strings.HasPrefix(v.Key, "limits.") {
			v.Source += "; nobody holds this limit yet"
		}
		content.Values = append(content.Values, v)
	}
	for _, from := range c.from {
		digest, err := digestOf(from.folder)
		if err != nil {
			return err
		}
		content.Layers = append(content.Layers, pageLayer{from.source, digest, from.text})
	}
	out := bytes.NewBufferString(pageStart)
	if err := pageForm.Execute(out, content); err != nil {
		return err
	}
	if ours, err := isPage(path); err != nil {
		return err
	} else if !ours {
		return findings{{Code: codeExists, File: path, Message: "this is not a page that `einherjar show` wrote"}}
	}
	return writeOwn(path, out.Bytes())
}

func isPage(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return false, err
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	start, err := io.ReadAll(io.LimitReader(file, int64(len(pageStart))))
	return string(start) == pageStart, err
}

// digestOf returns the digest of a layer's folder, as the library Brokkr names it.
func digestOf(folder string) (string, error) {
	var files []bundle.File
	for _, name := range []string{profile.HeadFile, profile.InstructionsFile, profile.CasesFile} {
		data, err := os.ReadFile(filepath.Join(folder, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		files = append(files, bundle.File{Path: name, Content: data})
	}
	list, err := bundle.ListOf(files)
	if err != nil {
		return "", err
	}
	return bundle.Digest(list), nil
}
