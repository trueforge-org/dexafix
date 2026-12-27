package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An administrator finds the flags and variables of the YOW gateway in the admin docs, not in the
// code, so each one the commands take has to be named there.
func TestEveryYOWFlagAndVariableIsInTheAdminDocs(t *testing.T) {
	read := func(pattern string) string {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("no files for %s: %v", pattern, err)
		}
		var all strings.Builder
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			all.Write(b)
		}
		return all.String()
	}
	code, docs := read("cmd/*.go"), read("docs/admin/*.md")
	// A flag as it is registered, and a variable as it is read.
	found := regexp.MustCompile(`Flags\(\)\.\w+\("(yow-[a-z-]+)"|"(DEXAFIX_YOW_[A-Z_]+)"`).FindAllStringSubmatch(code, -1)
	if len(found) == 0 {
		t.Fatal("found no YOW flag in cmd")
	}
	for _, m := range found {
		name := m[2]
		if m[1] != "" {
			name = "--" + m[1]
		}
		if !strings.Contains(docs, name) {
			t.Errorf("docs/admin does not name %s", name)
		}
	}
}
