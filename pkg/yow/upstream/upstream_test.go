package upstream

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func TestTheEmbeddedDataIsYOWsOwn(t *testing.T) {
	if !strings.HasPrefix(License(), "MIT License") || !strings.Contains(License(), "Tom Anthony") {
		t.Fatalf("licence: %.60q", License())
	}
	var vectors []struct {
		Zone       string `json:"zone"`
		UTCSeconds int64  `json:"utcSeconds"`
	}
	if err := json.Unmarshal(TimeVectors(), &vectors); err != nil || len(vectors) < 8 {
		t.Fatalf("vectors: %v (%d)", err, len(vectors))
	}
	// The accessor returns a copy, so a caller cannot change the embedded data.
	v := TimeVectors()
	v[0] = 'X'
	if !bytes.HasPrefix(TimeVectors(), []byte("[")) {
		t.Fatal("TimeVectors returned shared memory")
	}
	onDisk, err := os.ReadFile("data/contracts/time/v1/vectors.json")
	if err != nil || !bytes.Equal(onDisk, TimeVectors()) {
		t.Fatalf("embedded vectors differ from the file: %v", err)
	}
}

func TestTheBridgeContractIsEmbeddedUnchanged(t *testing.T) {
	for name, get := range map[string]func() []byte{"command.schema.json": CommandSchema, "commands.json": Commands} {
		onDisk, err := os.ReadFile("data/contracts/bridge/v1/" + name)
		if err != nil || !bytes.Equal(onDisk, get()) || !json.Valid(get()) {
			t.Fatalf("%s: %v", name, err)
		}
		b := get()
		b[0] = 'X'
		if !json.Valid(get()) {
			t.Fatalf("%s returned shared memory", name)
		}
	}
}

func TestUpstreamMDNamesTheCommitAndEveryFile(t *testing.T) {
	b, err := os.ReadFile("UPSTREAM.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.Contains(text, Commit) || !strings.Contains(text, "MIT") {
		t.Error("UPSTREAM.md must name the commit and the licence")
	}
	if !strings.HasPrefix(Repository, "https://github.com/") || len(Commit) != 40 {
		t.Errorf("repository %q commit %q", Repository, Commit)
	}
	for _, f := range Files {
		if !strings.Contains(text, "`"+f+"`") {
			t.Errorf("UPSTREAM.md does not list %s", f)
		}
	}
	for _, f := range recipeCopies(t) {
		if !strings.Contains(text, "| `"+f+"` | `") {
			t.Errorf("UPSTREAM.md does not say which commit %s came from", f)
		}
	}
	for symbol, target := range Mirror {
		path, fn, ok := strings.Cut(target, "#")
		if !ok || fn == "" || !contains(Files, path) {
			t.Errorf("%s maps to %q: not a listed file#function", symbol, target)
		}
	}
	if !sort.StringsAreSorted(Files) {
		t.Error("Files must stay sorted")
	}
}

// The reuse page lists everything that is copied or translated, at the commit we follow.
func TestTheReusePageNamesTheCommitAndEveryFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "developer", "25-yow-reuse.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.Contains(text, Commit) {
		t.Errorf("the reuse page does not name %s", Commit)
	}
	want := append([]string(nil), Files...)
	for _, target := range Mirror {
		path, _, _ := strings.Cut(target, "#")
		want = append(want, path)
	}
	err = filepath.WalkDir("data", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			want = append(want, strings.TrimPrefix(filepath.ToSlash(path), "data/"))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, recipeCopies(t)...)
	for _, f := range want {
		if !strings.Contains(text, "`"+f+"`") {
			t.Errorf("the reuse page does not list %s", f)
		}
	}
}

// recipeCopies are YOW's recipes in the tree, by their path in the repository.
func recipeCopies(t *testing.T) []string {
	t.Helper()
	root := repoRoot(t)
	files, err := filepath.Glob(filepath.Join(root, "pkg", "recipes", "*", "*", "yow*.json"))
	if err != nil || len(files) < 7 {
		t.Fatalf("%v %v", files, err)
	}
	for i, f := range files {
		rel, err := filepath.Rel(root, f)
		if err != nil {
			t.Fatal(err)
		}
		files[i] = filepath.ToSlash(rel)
	}
	return files
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// mirrorComments returns the yow:mirror lines of a comment group.
func mirrorLines(g *ast.CommentGroup) []*ast.Comment {
	var out []*ast.Comment
	if g == nil {
		return nil
	}
	for _, c := range g.List {
		if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(c.Text, "//")), MirrorPrefix) {
			out = append(out, c)
		}
	}
	return out
}

func mirrorTarget(c *ast.Comment) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(c.Text, "//")), MirrorPrefix))
}

func receiverName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return receiverName(x.X)
	case *ast.IndexExpr:
		return receiverName(x.X)
	case *ast.Ident:
		return x.Name
	}
	return ""
}

func TestTheMirrorMapAgreesWithTheCommentsUnderPkgYOWAndPkgWithings(t *testing.T) {
	root := repoRoot(t)
	found := map[string]string{}
	walk := func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		attached := map[*ast.Comment]bool{}
		note := func(g *ast.CommentGroup, key string) {
			for _, c := range mirrorLines(g) {
				attached[c] = true
				if old, dup := found[key]; dup {
					t.Errorf("%s has two yow:mirror comments (%s, %s)", key, old, mirrorTarget(c))
				}
				found[key] = mirrorTarget(c)
			}
		}
		pkg := file.Name.Name
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				key := pkg + "." + d.Name.Name
				if d.Recv != nil && len(d.Recv.List) == 1 {
					key = pkg + "." + receiverName(d.Recv.List[0].Type) + "." + d.Name.Name
				}
				note(d.Doc, key)
			case *ast.GenDecl:
				note(d.Doc, pkg+"."+genName(d))
				for _, s := range d.Specs {
					switch sp := s.(type) {
					case *ast.TypeSpec:
						note(sp.Doc, pkg+"."+sp.Name.Name)
					case *ast.ValueSpec:
						note(sp.Doc, pkg+"."+sp.Names[0].Name)
					}
				}
			}
		}
		for _, g := range file.Comments {
			for _, c := range mirrorLines(g) {
				if !attached[c] {
					t.Errorf("%s: yow:mirror comment is not part of a declaration's doc comment", fset.Position(c.Pos()))
				}
			}
		}
		return nil
	}
	for _, tree := range []string{"yow", "withings"} {
		if err := filepath.WalkDir(filepath.Join(root, "pkg", tree), walk); err != nil {
			t.Fatal(err)
		}
	}
	for key, target := range found {
		if Mirror[key] != target {
			t.Errorf("%s: comment says %q, mirror.go says %q", key, target, Mirror[key])
		}
	}
	for key, target := range Mirror {
		if _, ok := found[key]; !ok {
			t.Errorf("mirror.go maps %s to %s but no declaration carries the comment", key, target)
		}
	}
	if len(found) < 20 {
		t.Errorf("suspiciously few mirror comments: %d", len(found))
	}
}

func genName(d *ast.GenDecl) string {
	if len(d.Specs) != 1 {
		return ""
	}
	switch sp := d.Specs[0].(type) {
	case *ast.TypeSpec:
		return sp.Name.Name
	case *ast.ValueSpec:
		return sp.Names[0].Name
	}
	return ""
}

func TestNoMirrorCommentAppearsOutsidePkgYOWAndPkgWithings(t *testing.T) {
	root := repoRoot(t)
	yow, withings := filepath.Join(root, "pkg", "yow"), filepath.Join(root, "pkg", "withings")
	parsed := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".claude", "node_modules", "vendor", "testdata": // .claude holds worktrees
				return fs.SkipDir
			}
			if path == yow || path == withings {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil // a file being edited elsewhere is not this test's concern
		}
		parsed++
		for _, g := range file.Comments {
			if len(mirrorLines(g)) > 0 {
				t.Errorf("%s carries a yow:mirror comment outside pkg/yow and pkg/withings", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if parsed < 50 {
		t.Fatalf("suspiciously few files parsed: %d", parsed)
	}
}

func TestRepoRootFindsGoMod(t *testing.T) {
	if _, err := os.Stat(filepath.Join(repoRoot(t), "go.mod")); err != nil {
		t.Fatal(err)
	}
}

// The binaries hold translated YOW code and OpenThings' recipes, so their notices ship with the
// image and the release archives, those of the bridge program included.
func TestTheNoticeShipsWithTheBinary(t *testing.T) {
	root := repoRoot(t)
	for file, want := range map[string]string{
		"THIRD_PARTY_NOTICES": License() + "\n" + OpenThingsLicense(),
		"Dockerfile.ci":       "\nCOPY THIRD_PARTY_NOTICES /THIRD_PARTY_NOTICES\n",
		".dockerignore":       "\n!THIRD_PARTY_NOTICES\n",
		".goreleaser.yaml":    "\n      - THIRD_PARTY_NOTICES\n",

		"bridge/packaging/package.sh": `cp "$root/LICENSE" "$root/THIRD_PARTY_NOTICES" "$1/"`,
	} {
		b, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		if file == "THIRD_PARTY_NOTICES" {
			for _, notice := range []string{License(), OpenThingsLicense()} {
				if !strings.Contains(string(b), notice) {
					t.Errorf("%s does not carry the notice", file)
				}
			}
			continue
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s does not carry the notice", file)
		}
	}
}

// OpenThings is not YOW: its recipes live in their own folder with their own licence and source
// note, and the YOW lists do not name them.
func TestTheOpenThingsNoticeAndSourceNote(t *testing.T) {
	if !strings.HasPrefix(OpenThingsLicense(), "MIT License") || !strings.Contains(OpenThingsLicense(), "OpenThings Contributors") {
		t.Fatalf("licence: %.60q", OpenThingsLicense())
	}
	onDisk, err := os.ReadFile("openthings/LICENSE")
	if err != nil || onDisk == nil || string(onDisk) != OpenThingsLicense() {
		t.Fatalf("embedded licence differs from the file: %v", err)
	}
	note, err := os.ReadFile("openthings/SOURCE.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{OpenThingsRepository, OpenThingsCommit,
		"custom_components/openthings/firmware_recipes/wsm02_yow_105.recipe.json",
		"custom_components/openthings/firmware_recipes/wsm02_yow_129.recipe.json"} {
		if !strings.Contains(string(note), want) {
			t.Errorf("SOURCE.md does not name %q", want)
		}
	}
	if !strings.HasPrefix(OpenThingsRepository, "https://github.com/") || len(OpenThingsCommit) != 40 {
		t.Errorf("repository %q commit %q", OpenThingsRepository, OpenThingsCommit)
	}
	for _, f := range Files {
		if strings.Contains(f, "openthings") {
			t.Errorf("the YOW file list names OpenThings' %s", f)
		}
	}
}

// The workflow that runs YOW's own tools against DexaFix checks out the commit we follow.
func TestTheWorkflowTestsThePinnedCommit(t *testing.T) {
	root := repoRoot(t)
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !strings.Contains(read(".github/workflows/ci.yaml"), "YOW_COMMIT: "+Commit+"\n") {
		t.Errorf("the yow job of ci.yaml does not set YOW_COMMIT to %s", Commit)
	}
	if !strings.Contains(read("pkg/yow/upstream/UPSTREAM.md"), "**Pinned commit:** `"+Commit+"`") {
		t.Errorf("UPSTREAM.md does not pin %s", Commit)
	}
}
