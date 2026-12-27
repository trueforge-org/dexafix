package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tree writes files (path relative to the docs folder -> content) and returns the folder.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func good() map[string]string {
	return map[string]string{
		"user/01-first.md":      "# First {#first-page}\n\n## Part one\n\nSee [admin](../admin/01-setup.md#the-setup), [here](#part-one), [index](../index.md), [code](../../AGENTS.md#rules) and [web](https://example.com).\n\n| a | b |\n| - | - |\n| 1 | **2** |\n\n### Deep `code` heading\n",
		"admin/01-setup.md":     "# Setup\n\n## The setup {#the-setup}\n\nBack to [first](../user/01-first.md).\n",
		"developer/02-notes.md": "# Notes\n\nTo [abs](/docs) and [mail](mailto:a@example.com).\n",
	}
}

func TestGenerateWritesPagesAndIndex(t *testing.T) {
	docs, out := tree(t, good()), filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "stale.html"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generate(docs, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "stale.html")); !os.IsNotExist(err) {
		t.Error("a stale file was kept")
	}
	page, _ := os.ReadFile(filepath.Join(out, "user", "first.html"))
	for _, want := range []string{
		`href="/docs/admin/setup#the-setup"`, `href="#part-one"`, `href="/docs"`,
		`href="https://github.com/trueforge-org/dexafix/blob/main/AGENTS.md#rules"`,
		`href="https://example.com"`, `<div class="scroll"><table>`, `id="part-one"`, `id="first-page"`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("first.html lacks %s:\n%s", want, page)
		}
	}
	var idx Index
	data, _ := os.ReadFile(filepath.Join(out, "index.json"))
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatal(err)
	}
	if idx.Anchors["the-setup"] != "admin/setup" || idx.Anchors["first-page"] != "user/first" {
		t.Errorf("anchors = %v", idx.Anchors)
	}
	first := idx.Sections[0].Pages[0]
	if first.Title != "First" || len(first.TOC) != 2 || first.TOC[1].Title != "Deep code heading" || first.TOC[1].Level != 3 {
		t.Errorf("first page = %+v", first)
	}
	if len(idx.Sections) != 4 || idx.Sections[2].Pages[0].Slug != "notes" {
		t.Errorf("sections = %+v", idx.Sections)
	}
}

func TestGenerateFailsClearly(t *testing.T) {
	with := func(name, body string) map[string]string {
		m := good()
		m[name] = body
		return m
	}
	cases := map[string]struct {
		files map[string]string
		want  string
	}{
		"a link to a missing page":    {with("user/01-first.md", "# T\n\n[x](../admin/09-none.md)\n"), "page that does not exist"},
		"a link to a missing heading": {with("user/01-first.md", "# T\n\n[x](#nowhere)\n"), "heading that does not exist"},
		"a page without a title":      {with("user/01-first.md", "no heading\n"), "no # title"},
		"a file that is not numbered": {with("user/notes.md", "# N\n"), "NN-name.md"},
		"the same explicit id twice":  {with("admin/02-other.md", "# O\n\n## S {#the-setup}\n"), "is used on"},
		"nothing to convert":          {map[string]string{"index.md": "# x\n"}, "no pages found"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := generate(tree(t, c.files), t.TempDir())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestGenerateReportsFileSystemFailures(t *testing.T) {
	docs := tree(t, good())
	// A file where a folder must be created.
	out := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(out, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generate(docs, filepath.Join(out, "site")); err == nil {
		t.Error("an output folder below a file did not fail")
	}
	// A directory named like a page.
	bad := tree(t, map[string]string{"user/01-dir.md/x": "x"})
	if err := generate(bad, t.TempDir()); err == nil {
		t.Error("a directory named like a page did not fail")
	}
}

func TestRun(t *testing.T) {
	docs, out := tree(t, good()), t.TempDir()
	var stderr bytes.Buffer
	if code := run([]string{"-docs", docs, "-out", out}, &stderr); code != 0 {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	if code := run([]string{"-docs", t.TempDir(), "-out", out}, &stderr); code != 1 || !strings.Contains(stderr.String(), "docsgen:") {
		t.Errorf("code %d, stderr %q", code, stderr.String())
	}
	if code := run([]string{"-nope"}, &stderr); code != 2 {
		t.Errorf("a bad flag gave code %d", code)
	}
}

func TestMainExitsWithTheCodeOfRun(t *testing.T) {
	oldExit, oldArgs := exit, os.Args
	t.Cleanup(func() { exit, os.Args = oldExit, oldArgs })
	got := -1
	exit = func(code int) { got = code }
	os.Args = []string{"docsgen", "-docs", "["}
	main()
	if got != 1 {
		t.Errorf("exit code %d, want 1 for a docs folder that is not a valid pattern", got)
	}
}

// copied is good() with a copy of somebody else's repository.
func copied() map[string]string {
	m := good()
	const dir = "research/withings-ble-protocol-study/"
	m["research/01-about.md"] = "# About\n\n[start](withings-ble-protocol-study/README.md#start) [data](withings-ble-protocol-study/docs/data.json) ![i](withings-ble-protocol-study/docs/a.png)\n"
	m[dir+"README.md"] = "# Study\n\n## Start\n\n[dev](docs/BIG_DEVICE.md#part) [gone](docs/GONE.md#x) [no part](docs/BIG_DEVICE.md#none) [lost](#lost) [folder](docs) [pic](docs/a.png)\n"
	m[dir+"DISCLAIMER.md"] = "# Disclaimer\n"
	m[dir+"docs/BIG_DEVICE.md"] = "## Part\n\n![picture](a.png)\n"
	m[dir+"docs/a.png"] = "PNG"
	m[dir+"docs/unused.png"] = "PNG"
	m[dir+"docs/data.json"] = "{}"
	return m
}

const firmwareDir = "research/firmware-analysis/"

func TestFirmwareCollectionRendersOnlyItsPagesWithoutCredit(t *testing.T) {
	out := t.TempDir()
	files := copied()
	files[firmwareDir+"README.md"] = "# Collection\n\n[Report](device/v1/notes.md#report-overview)\n"
	files[firmwareDir+"device/v1/notes.md"] = "# First report\n\n## Overview {#report-overview}\n\n[Newer](../v2/notes.md#summary) [Index](../../../../index.md)\n"
	files[firmwareDir+"device/v2/notes.md"] = "# Later report\n\n## Summary\n\n[Collection](../../README.md)\n"
	// Out-of-scope markdown is not even parsed (these files have no title).
	for _, ignored := range []string{
		"developer/nested/notes.md", "research/other/device/v1/notes.md",
		firmwareDir + "notes.md", firmwareDir + "device/README.md", firmwareDir + "device/v1/extra/notes.md",
		firmwareDir + "_local/device/private.md",
	} {
		files[ignored] = "No title\n"
	}
	// Use the explicit id in a cross-page link, just as numbered first-party pages do.
	files["developer/02-notes.md"] += "\n[Report](../" + firmwareDir + "device/v1/notes.md#report-overview)\n"
	if err := generate(tree(t, files), out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatal(err)
	}
	const first = "firmware-analysis-device-v1-notes"
	const later = "firmware-analysis-device-v2-notes"
	const readme = "firmware-analysis-readme"
	pages := idx.Sections[3].Pages
	if len(pages) != 7 {
		t.Fatalf("research pages = %+v, want four existing and three collection pages", pages)
	}
	for i, want := range []Page{{Slug: readme, Title: "Collection"}, {Slug: first, Title: "First report"}, {Slug: later, Title: "Later report"}} {
		if got := pages[4+i]; got.Slug != want.Slug || got.Title != want.Title || got.Credit != nil {
			t.Errorf("collection page = %+v, want slug %q, title %q and no credit", got, want.Slug, want.Title)
		}
	}
	if got := idx.Anchors["report-overview"]; got != "research/"+first {
		t.Errorf("report-overview points to %q", got)
	}
	for page, wants := range map[string][]string{
		"developer/notes":    {`href="/docs/research/` + first + `#report-overview"`},
		"research/" + readme: {`href="/docs/research/` + first + `#report-overview"`},
		"research/" + first:  {`href="/docs/research/` + later + `#summary"`, `href="/docs"`},
		"research/" + later:  {`href="/docs/research/` + readme + `"`},
	} {
		html, err := os.ReadFile(filepath.Join(out, page+".html"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(html), want) {
				t.Errorf("%s lacks %s:\n%s", page, want, html)
			}
		}
	}
}

func TestFirmwareCollectionRejectsEmbeddingLocalImages(t *testing.T) {
	files := good()
	files[firmwareDir+"README.md"] = "# Collection\n\n![Private](_local/device/private.png)\n"
	files[firmwareDir+"_local/device/private.png"] = "local test fixture"
	if err := generate(tree(t, files), t.TempDir()); err == nil || !strings.Contains(err.Error(), "cannot embed local firmware artifact") {
		t.Fatalf("generate error = %v, want local artifact error", err)
	}
}

func TestFirmwareCollectionReportsInvalidPages(t *testing.T) {
	const page = firmwareDir + "device/v1/notes.md"
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"missing title", map[string]string{page: "## Notes\n"}, "no # title"},
		{"missing heading", map[string]string{page: "# Notes\n\n[x](other.md#missing)\n", firmwareDir + "device/v1/other.md": "# Other\n"}, "heading that does not exist"},
		{"directory named like a page", map[string]string{page + "/child": ""}, "notes.md"},
		{"colliding slug", map[string]string{page: "# Notes\n", "research/01-firmware-analysis-device-v1-notes.md": "# Top-level page\n"}, `share the slug "firmware-analysis-device-v1-notes"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := generate(tree(t, tc.files), t.TempDir()); err == nil || !strings.Contains(err.Error(), page) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want the page path and %q", err, tc.want)
			}
		})
	}
}

func TestACopiedRepositoryBecomesPagesWithCredit(t *testing.T) {
	out := t.TempDir()
	if err := generate(tree(t, copied()), out); err != nil {
		t.Fatal(err)
	}
	var idx Index
	data, _ := os.ReadFile(filepath.Join(out, "index.json"))
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, p := range idx.Sections[3].Pages {
		slugs = append(slugs, p.Slug)
		if (p.Credit == nil) != (p.Slug == "about") {
			t.Errorf("%s: credit = %+v", p.Slug, p.Credit)
		}
	}
	const prefix = "withings-ble-protocol-study-"
	if got, want := strings.Join(slugs, " "), "about "+prefix+"readme "+prefix+"disclaimer "+prefix+"docs-big-device"; got != want {
		t.Fatalf("pages = %s, want %s", got, want)
	}
	device := idx.Sections[3].Pages[3]
	source := upstreams[0].source
	if device.Title != "BIG_DEVICE.md" || device.Credit.Author != "Robert Worne" ||
		device.Credit.Original != source+"/docs/BIG_DEVICE.md" || device.Credit.LicenseURL != repoBlob+"docs/research/withings-ble-protocol-study/LICENSE" {
		t.Errorf("a page without a title: %+v, credit %+v", device, device.Credit)
	}
	for page, wants := range map[string][]string{
		"about": {`href="/docs/research/` + prefix + `readme#start"`,
			`href="` + repoBlob + `docs/research/withings-ble-protocol-study/docs/data.json"`,
			`<img loading="lazy" src="/docs-files/research/withings-ble-protocol-study/docs/a.png"`},
		prefix + "readme": {`href="/docs/research/` + prefix + `docs-big-device#part"`,
			`href="` + source + `/docs/GONE.md#x"`, `href="` + source + `/docs/BIG_DEVICE.md#none"`,
			`href="` + source + `/README.md#lost"`,
			`href="` + repoBlob + `docs/research/withings-ble-protocol-study/docs"`,
			`href="/docs-files/research/withings-ble-protocol-study/docs/a.png"`},
	} {
		html, _ := os.ReadFile(filepath.Join(out, "research", page+".html"))
		for _, want := range wants {
			if !strings.Contains(string(html), want) {
				t.Errorf("%s lacks %s:\n%s", page, want, html)
			}
		}
	}
	files := filepath.Join(out, "files", "research", "withings-ble-protocol-study", "docs")
	if b, err := os.ReadFile(filepath.Join(files, "a.png")); err != nil || string(b) != "PNG" {
		t.Errorf("the image was not copied: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(files, "unused.png")); !os.IsNotExist(err) {
		t.Error("an image that no page uses was copied")
	}
}

func TestACopiedRepositoryReportsFileSystemFailures(t *testing.T) {
	const dir = "research/withings-ble-protocol-study/"
	for name, file := range map[string]string{
		"a folder named like a page":   dir + "docs/x.md/x",
		"a folder named like an image": dir + "docs/x.png/x",
	} {
		t.Run(name, func(t *testing.T) {
			m := copied()
			m[file] = "x"
			m[dir+"README.md"] = "# Study\n\n## Start\n\n![x](docs/x.png)\n"
			if err := generate(tree(t, m), t.TempDir()); err == nil {
				t.Error("no error")
			}
		})
	}
}
