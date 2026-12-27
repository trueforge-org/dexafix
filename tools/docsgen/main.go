// Command docsgen turns the markdown in docs/{user,admin,developer,research} into the HTML fragments and
// the index that the web frontend embeds (pkg/frontend/docsite). It runs at build time through
// go:generate, so the binary never contains a markdown library.
//
//	go run ./tools/docsgen -docs docs -out pkg/frontend/docsite
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// repoBlob is where a link to a file outside docs/ points.
const repoBlob = "https://github.com/trueforge-org/dexafix/blob/main/"

// sections lists the audiences in the order the web UI shows them.
var sections = []Section{
	{ID: "user", Title: "Using DexaFix", Blurb: "For people who use the web interface: accounts, scans, readings, estimates and imports."},
	{ID: "admin", Title: "Running a server", Blurb: "For the administrator who installs, configures and runs DexaFix."},
	{ID: "developer", Title: "Developing DexaFix", Blurb: "For people who change the code or write scripts against the JSON API."},
	{ID: "research", Title: "Withings protocol research", Blurb: "For people who study how Withings devices work: firmware analysis and copies of research by others. Copied pages name their authors."},
}

// upstream is a repository of somebody else, copied into a folder of a section. Its files are never
// edited, so its pages are not numbered, and a link that is broken there may be broken here.
type upstream struct {
	section, dir string
	source       string // the repository at the copied commit, without a slash at the end
	credit       Credit
}

var upstreams = []upstream{{
	section: "research",
	dir:     "withings-ble-protocol-study",
	source:  "https://github.com/rworne/withings-ble-protocol-study/blob/4cdb5099fcb6badb68ccd69a292af85ed61a634f",
	credit: Credit{
		Project: "Withings BLE Protocol Study",
		Author:  "Robert Worne",
		License: "MIT License",
	},
}}

// Credit names who wrote a page that is not ours. The app shows it above the page.
type Credit struct {
	Project    string `json:"project"`
	Author     string `json:"author"`
	License    string `json:"license"`
	LicenseURL string `json:"license_url"`
	Original   string `json:"original"` // this page in the author's repository, at the copied commit
}

// Section is one audience with its pages.
type Section struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Blurb string `json:"blurb"`
	Pages []Page `json:"pages"`
}

// Page is one markdown file.
type Page struct {
	Slug   string  `json:"slug"`
	Title  string  `json:"title"`
	TOC    []Entry `json:"toc,omitempty"`
	Credit *Credit `json:"credit,omitempty"` // nil for our own pages
}

// Entry is one heading of a page, for its table of contents.
type Entry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Level int    `json:"level"`
}

// Index is index.json: the sections and where each explicit heading id lives.
type Index struct {
	Sections []Section         `json:"sections"`
	Anchors  map[string]string `json:"anchors"`
}

type parsed struct {
	section, slug, src string // src is the path of the markdown file, relative to the docs folder
	source             []byte
	doc                ast.Node
	ids                map[string]bool
	from               *upstream // nil for our own pages
}

// original is the address of a file of the copied repository in the author's own.
func (u *upstream) original(src string) string {
	return u.source + "/" + strings.TrimPrefix(src, u.section+"/"+u.dir+"/")
}

// exit ends the process. It is a variable so that a test can run main without ending the test.
var exit = os.Exit

func main() { exit(run(os.Args[1:], os.Stderr)) }

// run is main without the process: it returns the exit code.
func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("docsgen", flag.ContinueOnError)
	flags.SetOutput(stderr)
	docs := flags.String("docs", "docs", "folder with the markdown pages")
	out := flags.String("out", "docsite", "folder to write the HTML and index.json to")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if err := generate(*docs, *out); err != nil {
		fmt.Fprintln(stderr, "docsgen:", err)
		return 1
	}
	return 0
}

var numbered = regexp.MustCompile(`^\d+-(.+)\.md$`)

const localFirmware = "research/firmware-analysis/_local/"

// generate reads every page and rewrites the output folder.
func generate(docs, out string) error {
	md := goldmark.New(
		goldmark.WithExtensions(extension.Table),
		goldmark.WithParserOptions(parser.WithAutoHeadingID(), parser.WithAttribute()),
	)
	var pages []*parsed
	byFile := map[string]*parsed{}
	add := func(p *parsed) error {
		src, err := os.ReadFile(filepath.Join(docs, filepath.FromSlash(p.src)))
		if err != nil {
			return err
		}
		p.source, p.ids = src, map[string]bool{}
		p.doc = md.Parser().Parse(text.NewReader(src))
		byFile[p.src] = p
		pages = append(pages, p)
		return nil
	}
	for _, sec := range sections {
		files, err := filepath.Glob(filepath.Join(docs, sec.ID, "*.md"))
		if err != nil {
			return err
		}
		sort.Strings(files)
		for _, f := range files {
			m := numbered.FindStringSubmatch(filepath.Base(f))
			if m == nil {
				return fmt.Errorf("%s: the file name must be NN-name.md", f)
			}
			if err := add(&parsed{section: sec.ID, slug: m[1], src: sec.ID + "/" + filepath.Base(f)}); err != nil {
				return err
			}
		}
		for i := range upstreams {
			if u := &upstreams[i]; u.section == sec.ID {
				for _, src := range u.pages(docs) {
					if err := add(&parsed{section: sec.ID, slug: u.slug(src), src: src, from: u}); err != nil {
						return err
					}
				}
			}
		}
	}
	// The first-party firmware collection is separate from the copied research.
	const section = "research"
	const collection = section + "/firmware-analysis"
	root := os.DirFS(docs)
	readme, _ := fs.Glob(root, collection+"/README.md") // fixed, valid patterns
	reports, _ := fs.Glob(root, collection+"/*/*/*.md")
	researchSlugs := map[string]string{}
	for _, p := range pages {
		if p.section == section {
			researchSlugs[p.slug] = p.src
		}
	}
	for _, src := range append(readme, reports...) {
		if strings.HasPrefix(src, localFirmware) {
			continue
		}
		slug := pathSlug(section, src)
		if other, dup := researchSlugs[slug]; dup {
			return fmt.Errorf("%s and %s share the slug %q", other, src, slug)
		}
		researchSlugs[slug] = src
		if err := add(&parsed{section: section, slug: slug, src: src}); err != nil {
			return err
		}
	}
	if len(pages) == 0 {
		return fmt.Errorf("no pages found under %s", docs)
	}

	idx := Index{Anchors: map[string]string{}}
	for _, sec := range sections {
		idx.Sections = append(idx.Sections, Section{ID: sec.ID, Title: sec.Title, Blurb: sec.Blurb})
	}
	explicit := regexp.MustCompile(`\{#([\w-]+)\}\s*$`)
	for _, p := range pages {
		var entries []Entry
		title := ""
		_ = ast.Walk(p.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			h, ok := n.(*ast.Heading)
			if !ok || !entering {
				return ast.WalkContinue, nil
			}
			v, _ := h.AttributeString("id")
			id := string(v.([]byte))
			p.ids[id] = true
			label := plain(h, p.source)
			if h.Level == 1 && title == "" {
				title = label
			}
			if h.Level == 2 || h.Level == 3 {
				entries = append(entries, Entry{ID: id, Title: label, Level: h.Level})
			}
			return ast.WalkSkipChildren, nil
		})
		if title == "" && p.from != nil {
			title = path.Base(p.src)
		}
		if title == "" {
			return fmt.Errorf("%s: no # title", p.src)
		}
		// An id written in the markdown as {#id} is a stable target: it is listed, and unique.
		for _, line := range bytes.Split(p.source, []byte("\n")) {
			if !bytes.HasPrefix(line, []byte("#")) {
				continue
			}
			if m := explicit.FindSubmatch(line); m != nil {
				id := string(m[1])
				if other, dup := idx.Anchors[id]; dup {
					return fmt.Errorf("the heading id %q is used on %s and on %s/%s", id, other, p.section, p.slug)
				}
				idx.Anchors[id] = p.section + "/" + p.slug
			}
		}
		for i := range idx.Sections {
			if idx.Sections[i].ID == p.section {
				idx.Sections[i].Pages = append(idx.Sections[i].Pages, Page{Slug: p.slug, Title: title, TOC: entries, Credit: p.credit()})
			}
		}
	}

	_ = os.RemoveAll(out) // a failure shows when the first file is written
	for _, p := range pages {
		var rerr error
		_ = ast.Walk(p.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			var link *[]byte
			switch l := n.(type) {
			case *ast.Link:
				link = &l.Destination
			case *ast.Image:
				link = &l.Destination
			}
			if link != nil && entering {
				dest, err := rewrite(string(*link), p, docs, byFile)
				if name, ok := strings.CutPrefix(dest, filesURL); ok && err == nil {
					if strings.HasPrefix(path.Clean(name), localFirmware) {
						err = fmt.Errorf("cannot embed local firmware artifact: %s", name)
					} else {
						err = copyFile(filepath.Join(docs, name), filepath.Join(out, "files", name))
					}
				}
				if err != nil && rerr == nil {
					rerr = fmt.Errorf("%s: %w", p.src, err)
				}
				*link = []byte(dest)
			}
			return ast.WalkContinue, nil
		})
		if rerr != nil {
			return rerr
		}
		var buf bytes.Buffer
		_ = md.Renderer().Render(&buf, p.source, p.doc) // writing to a buffer cannot fail
		html := strings.NewReplacer("<table>", `<div class="scroll"><table>`, "</table>", "</table></div>",
			"<img src=", `<img loading="lazy" src=`).Replace(buf.String())
		if err := write(filepath.Join(out, p.section, p.slug+".html"), []byte(html)); err != nil {
			return err
		}
	}
	data, _ := json.MarshalIndent(idx, "", "  ") // plain strings and slices: cannot fail
	return write(filepath.Join(out, "index.json"), append(data, '\n'))
}

func write(name string, data []byte) error {
	return errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, data, 0o644))
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return write(to, data)
}

// pages lists the markdown files of the copy, relative to the docs folder: the README of the
// repository first, then by path. There are none when the docs folder has no copy.
func (u *upstream) pages(docs string) []string {
	var found []string
	first := u.section + "/" + u.dir + "/README.md"
	_ = fs.WalkDir(os.DirFS(docs), u.section+"/"+u.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && path.Ext(p) == ".md" {
			found = append(found, p)
		}
		return nil
	})
	sort.SliceStable(found, func(i, j int) bool { return found[i] == first && found[j] != first })
	return found
}

func (u *upstream) slug(src string) string { return pathSlug(u.section, src) }

// pathSlug makes the last part of a nested page's address from its path within the section.
func pathSlug(section, src string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(src, section+"/"), ".md")
	return strings.ToLower(strings.NewReplacer("/", "-", "_", "-").Replace(name))
}

func (p *parsed) credit() *Credit {
	if p.from == nil {
		return nil
	}
	c := p.from.credit
	c.LicenseURL = repoBlob + "docs/" + p.from.section + "/" + p.from.dir + "/LICENSE" // stays when the original goes
	c.Original = p.from.original(p.src)
	return &c
}

// plain returns the text of a node without markup.
func plain(n ast.Node, src []byte) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch t := c.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(src))
		default:
			b.WriteString(plain(c, src))
		}
	}
	return b.String()
}

// filesURL is where the app serves the images of the documentation.
const filesURL = "/docs-files/"

var image = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|svg)$`)

// rewrite turns a link of a page into one that works in the app: a page of the documentation
// becomes /docs/<section>/<slug>, an image below docs/ becomes /docs-files/<path>, and any other
// file of the repository becomes its GitHub address. A link to a page, file or heading that does
// not exist is an error on our own pages; on a copied page it leads to the author's repository.
func rewrite(dest string, from *parsed, docs string, byFile map[string]*parsed) (string, error) {
	if strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:") || strings.HasPrefix(dest, "/") {
		return dest, nil
	}
	file, frag, _ := strings.Cut(dest, "#")
	target, rel := from, from.src
	if file != "" {
		rel = path.Clean(path.Join(path.Dir(from.src), file))
		switch {
		case rel == "index.md":
			return "/docs", nil
		case strings.HasPrefix(rel, "../"):
			// Outside docs/: relative to the repository root, which is one level up.
			return repoBlob + strings.TrimPrefix(rel, "../") + hash(frag), nil
		}
		target = byFile[rel]
	}
	if target == nil {
		if _, err := os.Stat(filepath.Join(docs, filepath.FromSlash(rel))); err == nil {
			if image.MatchString(rel) {
				return filesURL + rel, nil
			}
			return repoBlob + "docs/" + rel + hash(frag), nil
		}
		if from.from != nil {
			return from.from.original(rel) + hash(frag), nil
		}
		return dest, fmt.Errorf("link to a page that does not exist: %s", dest)
	}
	if frag != "" && !target.ids[frag] {
		if from.from != nil {
			return from.from.original(rel) + hash(frag), nil
		}
		return dest, fmt.Errorf("link to a heading that does not exist: %s", dest)
	}
	if file == "" {
		return "#" + frag, nil
	}
	return "/docs/" + target.section + "/" + target.slug + hash(frag), nil
}

func hash(frag string) string {
	if frag == "" {
		return ""
	}
	return "#" + frag
}
