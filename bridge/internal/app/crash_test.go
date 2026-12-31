package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"testing"
)

func TestACrashLeavesItsTrace(t *testing.T) {
	if dir := os.Getenv("DEXAFIX_TEST_CRASH"); dir != "" { // the program that crashes
		if err := KeepCrashLog(dir); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { defer close(done); panic("the test crashes on purpose") }()
		<-done
		select {}
	}
	dir := filepath.Join(t.TempDir(), "state")
	cmd := exec.Command(os.Args[0], "-test.run=^TestACrashLeavesItsTrace$")
	cmd.Env = append(os.Environ(), "DEXAFIX_TEST_CRASH="+dir)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("it did not crash: %s", out)
	}
	got, err := os.ReadFile(filepath.Join(dir, "crash.log"))
	if err != nil || !bytes.Contains(got, []byte("the test crashes on purpose")) {
		t.Fatalf("%v: %s", err, got)
	}
}

func TestTheCrashLogIsKeptUntilItIsLarge(t *testing.T) {
	dir := t.TempDir()
	// After TempDir, so that it runs before the folder is removed: Windows keeps an open file.
	t.Cleanup(func() { _ = debug.SetCrashOutput(nil, debug.CrashOptions{}) })
	path := filepath.Join(dir, "crash.log")
	for size, kept := range map[int]bool{100: true, maxCrashLog + 1: false} {
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := KeepCrashLog(dir); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || (info.Size() == int64(size)) != kept {
			t.Fatalf("%d bytes: %v %v", size, info, err)
		}
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if KeepCrashLog(file) == nil {
		t.Fatal("a file is not a folder")
	}
	blocked := t.TempDir()
	if err := os.Mkdir(filepath.Join(blocked, "crash.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	if KeepCrashLog(blocked) == nil {
		t.Fatal("a folder is not a log")
	}
}
