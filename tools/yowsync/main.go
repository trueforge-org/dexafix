// Command yowsync shows what changed in YourOwnWeigh (YOW) since the commit DexaFix follows
// (upstream.Commit) and takes over what is copied from it. It is a developer tool, not part of the
// binary:
//
//	go run ./tools/yowsync -commit <40 hex digits> [-dry-run] [-repo DIR]
//
// It downloads the archive of the pinned and of the new commit from GitHub and reads both in memory:
// nothing of YOW's is unpacked or run. It only writes files it knows by name (pinned below) and the
// recipes of the models it knows, under pkg/recipes/<model>/<stock version>/yow<version>.json, from
// the numbers in the recipe, never a path taken from the archive. A recipe of another release or
// stock version is added beside the old one, which a person keeps or deletes. It prints what changed;
// the Go code is revisited by hand.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/upstream"
)

const (
	archives   = "https://codeload.github.com/tomanthony/YourOwnWeigh/tar.gz/"
	recipes    = "bridge/src/yow_bridge/firmware/recipes/"
	recipeTree = "pkg/recipes"
	upstreamGo = "pkg/yow/upstream/upstream.go"
	upstreamMD = "pkg/yow/upstream/UPSTREAM.md"
	workflow   = ".github/workflows/ci.yaml"

	maxFile    = 16 << 20
	maxArchive = 256 << 20
)

// copies maps each YOW file the repository copies unchanged to where the copy is. The recipes are
// copied too, to a place that follows from their content (recipePath).
var copies = map[string]string{
	"LICENSE":                                         "pkg/yow/upstream/data/LICENSE",
	"contracts/bridge/v1/command.schema.json":         "pkg/yow/upstream/data/contracts/bridge/v1/command.schema.json",
	"contracts/bridge/v1/commands.json":               "pkg/yow/upstream/data/contracts/bridge/v1/commands.json",
	"contracts/time/v1/vectors.json":                  "pkg/yow/upstream/data/contracts/time/v1/vectors.json",
	"contracts/withings/ws30-baseline.sanitized.json": "pkg/withings/capturecheck/testdata/ws30-baseline.sanitized.json",
}

var (
	exit     = os.Exit
	shaRE    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	pinnedRE = regexp.MustCompile("(\\*\\*Pinned commit:\\*\\* `)[0-9a-f]{40}(` \\()[^)]*(\\))")
	// rowRE is a row of the table of UPSTREAM.md that says which commit each recipe came from.
	rowRE = regexp.MustCompile("(?m)^\\| `" + recipeTree + "/[^`]+` \\| `[0-9a-f]{40}` \\|\n")
)

func main() { exit(run(os.Args[1:], archives, os.Stdout, os.Stderr)) }

// run is main without the process: it returns the exit code.
func run(args []string, base string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("yowsync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	commit := fs.String("commit", "", "the YOW commit to sync with (40 hex digits)")
	repo := fs.String("repo", ".", "the root of the DexaFix repository")
	dry := fs.Bool("dry-run", false, "only report, write nothing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !shaRE.MatchString(*commit) || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: yowsync -commit <40 hex digits> [-dry-run] [-repo DIR]")
		return 2
	}
	if err := sync(*repo, base, *commit, *dry, stdout); err != nil {
		fmt.Fprintln(stderr, "yowsync:", err)
		return 1
	}
	return 0
}

// tree is the files of one commit, by their path in the YOW repository.
type tree struct {
	files map[string][]byte
	date  time.Time
}

func fetch(base, commit string) (tree, error) {
	t := tree{files: map[string][]byte{}}
	client := &http.Client{Timeout: 2 * time.Minute}
	res, err := client.Get(base + commit)
	if err != nil {
		return t, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return t, fmt.Errorf("downloading %s: %s", commit, res.Status)
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		return t, fmt.Errorf("archive of %s: %w", commit, err)
	}
	limit := &io.LimitedReader{R: zr, N: maxArchive}
	tr := tar.NewReader(limit)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) && limit.N > 0 {
			return t, nil
		}
		if err != nil {
			return t, fmt.Errorf("archive of %s: %w", commit, err)
		}
		// Every name starts with the folder "<repository>-<commit>/". Links are not followed.
		_, name, ok := strings.Cut(h.Name, "/")
		if h.Typeflag != tar.TypeReg || !ok {
			continue
		}
		if h.Size > maxFile {
			return t, fmt.Errorf("archive of %s: %q is too large", commit, name)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return t, fmt.Errorf("archive of %s: %w", commit, err)
		}
		t.files[name], t.date = b, h.ModTime.UTC()
	}
}

func sync(repo, base, commit string, dry bool, out io.Writer) error {
	old, err := fetch(base, upstream.Commit)
	if err != nil {
		return err
	}
	cur, err := fetch(base, commit)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "YourOwnWeigh %s -> %s\n", upstream.Commit, commit)

	fmt.Fprintln(out, "\nMirrored files that changed:")
	n := 0
	for _, f := range upstream.Files {
		before, had := old.files[f]
		after, has := cur.files[f]
		switch {
		case !had:
			return fmt.Errorf("%s is not in the pinned commit", f)
		case !has:
			fmt.Fprintf(out, "  %s REMOVED\n", f)
		case !bytes.Equal(before, after):
			added, removed := lineDiff(before, after)
			fmt.Fprintf(out, "  %s +%d -%d\n", f, added, removed)
		default:
			continue
		}
		n++
		report(out, f, before, after)
	}
	none(out, n)

	listFiles(out, old, cur)
	checkPins(out, cur)

	writes := map[string][]byte{}
	for _, f := range slices.Sorted(maps.Keys(copies)) {
		local, err := readKnown(repo, copies[f])
		if err != nil {
			return err
		}
		if !bytes.Equal(local, old.files[f]) {
			fmt.Fprintf(out, "\nWARNING: %s differs from %s at the pinned commit\n", copies[f], f)
		}
		if b, ok := cur.files[f]; ok && !bytes.Equal(local, b) {
			writes[copies[f]] = b
		}
	}
	taken, err := takeRecipes(out, repo, old, cur, writes)
	if err != nil {
		return err
	}
	if b, ok := cur.files["LICENSE"]; ok && !bytes.Equal(b, old.files["LICENSE"]) {
		fmt.Fprintln(out, "\nWARNING: the licence changed: update THIRD_PARTY_NOTICES by hand")
	}
	if commit != upstream.Commit {
		if err := bump(repo, commit, cur.date, writes); err != nil {
			return err
		}
		for _, name := range taken {
			md, ok := record(writes[upstreamMD], name, commit)
			if !ok {
				fmt.Fprintf(out, "\nRecord by hand in %s: %s is from %s\n", upstreamMD, name, commit)
			}
			writes[upstreamMD] = md
		}
	}
	verb := "Written"
	if dry {
		verb = "Would be written (dry run)"
	}
	fmt.Fprintf(out, "\n%s:\n", verb)
	for _, name := range slices.Sorted(maps.Keys(writes)) {
		if !dry {
			full := filepath.Join(repo, name)
			err := os.MkdirAll(filepath.Dir(full), 0o755) // a new stock version has no folder yet
			if err == nil {
				err = os.WriteFile(full, writes[name], 0o644)
			}
			if err != nil {
				return err
			}
		}
		fmt.Fprintln(out, " ", name)
	}
	none(out, len(writes))
	if commit != upstream.Commit {
		fmt.Fprintln(out, "\nCheck by hand: docs/developer/25-yow-reuse.md (the pinned commit and what of YOW is used)")
	}
	return nil
}

func none(out io.Writer, n int) {
	if n == 0 {
		fmt.Fprintln(out, "  none")
	}
}

// readKnown reads a file of the repository that may be written. It must exist and be a plain file.
func readKnown(repo, name string) ([]byte, error) {
	full := filepath.Join(repo, name)
	info, err := os.Lstat(full)
	if err != nil {
		return nil, fmt.Errorf("%w (run from the repository root, or give -repo)", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", full)
	}
	return os.ReadFile(full)
}

// bump adds to writes the files that name the pinned commit. tools/yowcheck reads it from
// UPSTREAM.md, and the test of the workflow compares with upstream.Commit.
func bump(repo, commit string, date time.Time, writes map[string][]byte) error {
	for _, name := range []string{upstreamGo, upstreamMD, workflow} {
		b, err := readKnown(repo, name)
		if err != nil {
			return err
		}
		if !bytes.Contains(b, []byte(upstream.Commit)) {
			return fmt.Errorf("%s does not name the pinned commit %s", name, upstream.Commit)
		}
		if name == upstreamMD {
			// Only the pinned commit: the table keeps the commit each recipe came from.
			writes[name] = pinnedRE.ReplaceAll(b, []byte("${1}"+commit+"${2}committed "+date.Format(time.DateOnly)+"${3}"))
			continue
		}
		writes[name] = bytes.ReplaceAll(b, []byte(upstream.Commit), []byte(commit))
	}
	return nil
}

// record puts into the table of UPSTREAM.md the commit a recipe file came from; it reports whether
// there is a table.
func record(md []byte, name, commit string) ([]byte, bool) {
	row := []byte("| `" + name + "` | `" + commit + "` |\n")
	rows := rowRE.FindAllIndex(md, -1)
	for _, r := range rows {
		if bytes.HasPrefix(md[r[0]:], []byte("| `"+name+"` |")) {
			return slices.Concat(md[:r[0]], row, md[r[1]:]), true
		}
	}
	if len(rows) == 0 {
		return md, false
	}
	end := rows[len(rows)-1][1]
	return slices.Concat(md[:end], row, md[end:]), true
}

// recipePath is where the copy of YOW's recipe of a model belongs. The model is one we know and both
// numbers are checked, so that nothing of the archive names a path.
func recipePath(key string, content []byte) (string, error) {
	var r struct {
		Model        string `json:"model"`
		StockVersion int    `json:"stockVersion"`
		Version      int    `json:"version"`
	}
	if err := json.Unmarshal(content, &r); err != nil {
		return "", err
	}
	if r.Model != key || r.StockVersion < 1 || r.StockVersion > 0xFFFF || r.Version < 1 || r.Version > 0xFFFF {
		return "", fmt.Errorf("model %q, stock version %d and version %d are not those of a recipe of %s",
			r.Model, r.StockVersion, r.Version, key)
	}
	return fmt.Sprintf("%s/%s/%d/yow%d.json", recipeTree, key, r.StockVersion, r.Version), nil
}

// readTarget reads what is where a recipe goes: nil when there is nothing. Every folder on the way
// must be a plain folder, so that a link cannot lead a write elsewhere.
func readTarget(repo, name string) ([]byte, error) {
	parts := strings.Split(name, "/")
	full := repo
	for i, part := range parts {
		full = filepath.Join(full, part)
		info, err := os.Lstat(full)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil || i < len(parts)-1 && !info.IsDir() {
			return nil, fmt.Errorf("%s is not a folder", full)
		}
	}
	return readKnown(repo, name)
}

// takeRecipes adds to writes the recipes of the new commit that are not in the tree as they are, and
// returns their names.
func takeRecipes(out io.Writer, repo string, old, cur tree, writes map[string][]byte) ([]string, error) {
	fmt.Fprintln(out, "\nFirmware recipes to take over:")
	var taken []string
	for _, f := range upstream.Files {
		key, ok := strings.CutPrefix(f, recipes)
		if !ok {
			continue
		}
		key = strings.TrimSuffix(key, ".json")
		before, err := recipePath(key, old.files[f])
		if err != nil {
			return nil, fmt.Errorf("%s at the pinned commit: %w", f, err)
		}
		local, err := readKnown(repo, before)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(local, old.files[f]) {
			fmt.Fprintf(out, "  WARNING: %s differs from %s at the pinned commit\n", before, f)
		}
		b, ok := cur.files[f]
		if !ok {
			continue // gone upstream; listed above
		}
		after, err := recipePath(key, b)
		if err != nil {
			fmt.Fprintf(out, "  NOT taken over: %s: %v\n", f, err)
			continue
		}
		there, err := readTarget(repo, after)
		if err != nil {
			return nil, err
		}
		if bytes.Equal(there, b) {
			continue
		}
		switch {
		case there == nil:
			fmt.Fprintf(out, "  %s is new; %s stays: keep or delete it by hand\n", after, before)
		case !bytes.Equal(b, old.files[f]):
			fmt.Fprintf(out, "  %s changed under the same version and is replaced\n", after)
		default:
			fmt.Fprintf(out, "  %s is restored\n", after)
		}
		writes[after] = b
		taken = append(taken, after)
	}
	none(out, len(taken))
	return taken, nil
}

// report names the Go symbols that translate a changed file and, for TypeScript, how much the
// translated function itself changed.
func report(out io.Writer, file string, before, after []byte) {
	for _, symbol := range slices.Sorted(maps.Keys(upstream.Mirror)) {
		target, name, _ := strings.Cut(upstream.Mirror[symbol], "#")
		if target != file {
			continue
		}
		state := "revisit"
		if strings.HasSuffix(file, ".ts") {
			a, b := declaration(before, name), declaration(after, name)
			switch {
			case a == nil:
				state = "not found by yowsync, check by hand"
			case b == nil:
				state = "gone"
			case bytes.Equal(a, b):
				state = "unchanged"
			default:
				added, removed := lineDiff(a, b)
				state = fmt.Sprintf("changed +%d -%d", added, removed)
			}
		}
		fmt.Fprintf(out, "    #%s: %s (%s)\n", name, state, symbol)
	}
}

// declaration finds a top-level or class-level TypeScript declaration by name, by indentation: it
// ends at the first line indented no deeper than its start that closes a block. It is a guide for the
// reader, not a parser.
func declaration(src []byte, name string) []byte {
	start := regexp.MustCompile(`^(\s*)(?:(?:export|default|async|private|public|protected|static|override)\s+)*(?:(?:function\*?|const|let|var|class)\s+` +
		regexp.QuoteMeta(name) + `\b|` + regexp.QuoteMeta(name) + `\s*(?:<[^>]*>)?\([^;]*$)`)
	lines := bytes.Split(src, []byte("\n"))
	for i, line := range lines {
		m := start.FindSubmatch(line)
		if m == nil {
			continue
		}
		if t := bytes.TrimSpace(line); bytes.HasSuffix(t, []byte(";")) {
			return line
		}
		for j := i + 1; j < len(lines); j++ {
			rest, ok := bytes.CutPrefix(lines[j], m[1])
			if ok && len(rest) > 0 && strings.IndexByte("}])", rest[0]) >= 0 && !bytes.HasSuffix(rest, []byte("{")) {
				return bytes.Join(lines[i:j+1], []byte("\n"))
			}
		}
		return bytes.Join(lines[i:], []byte("\n"))
	}
	return nil
}

// lineDiff counts the lines only the new text has and the lines only the old one has.
func lineDiff(before, after []byte) (added, removed int) {
	count := map[string]int{}
	for _, l := range strings.Split(string(before), "\n") {
		count[l]++
	}
	for _, l := range strings.Split(string(after), "\n") {
		count[l]--
	}
	for _, c := range count {
		added, removed = added+max(-c, 0), removed+max(c, 0)
	}
	return added, removed
}

// mirrored reports whether a file that appears or disappears is of interest: in a folder we take
// files from, a contract, a firmware or a migration.
func mirrored(name string) bool {
	for _, f := range upstream.Files {
		if dir := path.Dir(f); dir != "." && strings.HasPrefix(name, dir+"/") {
			return true
		}
	}
	return strings.HasPrefix(name, "contracts/") || strings.HasPrefix(name, "firmware/") ||
		strings.Contains(name, "migrations/")
}

// printable quotes a name from the archive that would do more than print.
func printable(name string) string {
	if q := strconv.Quote(name); q[1:len(q)-1] != name {
		return q
	}
	return name
}

func listFiles(out io.Writer, old, cur tree) {
	fmt.Fprintln(out, "\nNew or removed files in mirrored folders:")
	n, others := 0, 0
	all := maps.Clone(old.files)
	maps.Copy(all, cur.files)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		_, had := old.files[name]
		_, has := cur.files[name]
		switch {
		case had && has:
		case !mirrored(name):
			others++
		case has:
			n++
			fmt.Fprintln(out, "  new    ", printable(name))
		default:
			n++
			fmt.Fprintln(out, "  removed", printable(name))
		}
	}
	none(out, n)
	fmt.Fprintf(out, "  (%d added or removed elsewhere)\n", others)
}

// checkPins compares the recipes of the new commit with the pins and profiles written by hand.
func checkPins(out io.Writer, cur tree) {
	fmt.Fprintln(out, "\nFirmware recipes that differ from pkg/yow/profile:")
	n := 0
	for _, f := range yowprofile.Firmwares() {
		p, _ := yowprofile.Lookup(f.Model)
		var r struct { // the pin fields of a recipe
			StockVersion int    `json:"stockVersion"`
			Version      int    `json:"version"`
			SourceSize   int    `json:"sourceSize"`
			SourceSHA256 string `json:"sourceSha256"`
			OutputSize   int    `json:"outputSize"`
			OutputSHA256 string `json:"outputSha256"`
			URL          string `json:"url"`
			Bootloader   int    `json:"bootloader"`
			HostLimit    int    `json:"hostLimit"`
		}
		if err := json.Unmarshal(cur.files[recipes+p.YOWKey+".json"], &r); err != nil {
			n++
			fmt.Fprintf(out, "  %s: recipe missing or unreadable\n", p.YOWKey)
			continue
		}
		for _, c := range []struct {
			field    string
			pin, got any
		}{
			{"stockVersion", f.Stock.Version, r.StockVersion},
			{"version", f.Patched.Version, r.Version},
			{"sourceSize", f.Stock.Size, r.SourceSize},
			{"sourceSha256", f.Stock.SHA256, r.SourceSHA256},
			{"outputSize", f.Patched.Size, r.OutputSize},
			{"outputSha256", f.Patched.SHA256, r.OutputSHA256},
			{"url", f.StockURL, r.URL},
			{"bootloader", p.Bootloader, r.Bootloader},
			{"hostLimit", p.HostnameLimit, r.HostLimit},
		} {
			if c.pin != c.got {
				n++
				fmt.Fprintf(out, "  %s %s: pinned %v, recipe %#v\n", p.YOWKey, c.field, c.pin, c.got)
			}
		}
	}
	none(out, n)
}
