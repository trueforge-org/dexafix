package cmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
)

func testInit(t *testing.T) (initOptions, map[string]string) {
	t.Helper()
	root := t.TempDir()
	dirs := map[string]string{}
	for _, n := range []string{"host", "api", "web", "worker", "workersl", "body", "yow", "db", "dbsetup", "valkey"} {
		dirs[n] = filepath.Join(root, n)
	}
	return initOptions{
		hostDir: dirs["host"], apiDir: dirs["api"], webDir: dirs["web"], workerDirs: map[string]string{"withings": dirs["worker"], "strengthlevel": dirs["workersl"]}, bodyDir: dirs["body"], yowDir: dirs["yow"],
		dbDir: dirs["db"], dbsetupDir: dirs["dbsetup"], valkeyDir: dirs["valkey"],
		dbHost: "db", valkeyHost: "valkey", apiNames: []string{"api"}, bodyNames: []string{"body"}, validity: 30 * 24 * time.Hour, uid: -1, gid: -1,
	}, dirs
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// replaceFile puts new content in a file that may be read-only (init makes its secrets 0400 or 0444).
// Writing into such a file fails for its owner, and only root gets past that, so it is replaced, as
// somebody editing a secret by hand has to do.
func replaceFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func mode(t *testing.T, dir, name string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// Compose has no secrets: block, so a plain `docker compose up` works: every container reads what it
// needs from a volume of its own, and only that.
func TestSecretsInitFillsTheVolumes(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	host := func(n string) string { return readFile(t, d["host"], n) }
	same := map[string][][2]string{ // dir: {file in the host dir, file in the volume}
		"db":      {{"db_admin_password", "db_admin_password"}},
		"valkey":  {{"valkey_password", "valkey_password"}},
		"dbsetup": {{"db_password", "db_password"}, {"body_db_password", "body_db_password"}},
		"api":     {{"dsn", "dsn"}, {"encryption_key", "encryption_key"}},
		"body":    {{"body_dsn", "body_dsn"}, {"body_encryption_key", "body_encryption_key"}},
	}
	for dir, files := range same {
		for _, f := range files {
			if got := readFile(t, d[dir], f[1]); got != host(f[0]) {
				t.Errorf("%s/%s differs from the host file %s", dir, f[1], f[0])
			}
			if got := mode(t, d[dir], f[1]); got != 0o400 {
				t.Errorf("%s/%s mode %o, want 0400", dir, f[1], got)
			}
		}
	}
	// db-setup connects as the superuser to the maintenance database; the roles do not exist yet.
	if got, want := readFile(t, d["dbsetup"], "admin_dsn"), "postgres://postgres:"+host("db_admin_password")+"@db:5432/postgres?sslmode=disable"; got != want {
		t.Errorf("admin_dsn %q, want %q", got, want)
	}
	// Nothing reaches a container that does not need it.
	for dir, banned := range map[string][]string{
		"db":      {"db_password", "body_db_password", "encryption_key", "body_encryption_key", "admin_dsn", "valkey_password"},
		"valkey":  {"db_admin_password", "db_password", "encryption_key", "dsn"},
		"dbsetup": {"encryption_key", "body_encryption_key", "valkey_password", "dsn", "body_dsn"},
		"api":     {"db_admin_password", "admin_dsn", "body_dsn", "body_encryption_key"},
		"body":    {"db_admin_password", "admin_dsn", "dsn", "encryption_key"},
		"web":     {"dsn", "encryption_key", "body_dsn", "db_admin_password"},
		"worker":  {"dsn", "encryption_key", "body_dsn", "db_admin_password"},
	} {
		for _, n := range banned {
			if _, err := os.Stat(filepath.Join(d[dir], n)); err == nil {
				t.Errorf("%s/%s must not exist", dir, n)
			}
		}
	}

	// A password changed by hand on the host reaches the volumes at the next run.
	replaceFile(t, filepath.Join(d["host"], "db_admin_password"), strings.Repeat("a", 40)+"\n", 0o444)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, d["db"], "db_admin_password"); got != strings.Repeat("a", 40) {
		t.Errorf("db/db_admin_password %q did not follow the host file", got)
	}
	if !strings.Contains(readFile(t, d["dbsetup"], "admin_dsn"), ":"+strings.Repeat("a", 40)+"@") {
		t.Error("admin_dsn did not follow the host file")
	}
}

func TestSecretsInitCreatesEverything(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"db_admin_password", "db_password", "dsn", "encryption_key", "body_db_password", "body_dsn", "body_encryption_key", "valkey_password"} {
		if got := mode(t, d["host"], n); got != 0o444 {
			t.Errorf("host/%s mode %o, want 0444 (the containers run as other users)", n, got)
		}
	}
	if dsn := readFile(t, d["host"], "dsn"); !strings.HasPrefix(dsn, "postgres://dexafix:"+readFile(t, d["host"], "db_password")+"@db:5432/dexafix") {
		t.Errorf("dsn %q does not use the password on disk", dsn)
	}
	if dsn := readFile(t, d["host"], "body_dsn"); !strings.Contains(dsn, "dexafix_body:") || !strings.Contains(dsn, "search_path=body") {
		t.Errorf("body_dsn %q", dsn)
	}
	// The optional Valkey server: the password is kept on the host, the URL (with the password in it)
	// is for the api process only.
	if url := readFile(t, d["api"], fileValkeyURL); url != "redis://:"+readFile(t, d["host"], "valkey_password")+"@valkey:6379/0" {
		t.Errorf("valkey_url %q does not follow the password", url)
	}
	if got := mode(t, d["api"], fileValkeyURL); got != 0o400 {
		t.Errorf("valkey_url mode %o, want 0400", got)
	}
	for _, dir := range []string{"web", "worker", "body"} {
		if _, err := os.Stat(filepath.Join(d[dir], fileValkeyURL)); err == nil {
			t.Errorf("%s must not get the Valkey URL", dir)
		}
	}
	// The two doors that two processes share carry the same secret in both places.
	if readFile(t, d["api"], fileServiceSecret) != readFile(t, d["web"], fileServiceSecret) ||
		readFile(t, d["api"], fileWorkerSecret+"_withings") != readFile(t, d["worker"], fileWorkerSecret) ||
		readFile(t, d["api"], fileWorkerSecret+"_strengthlevel") != readFile(t, d["workersl"], fileWorkerSecret) ||
		readFile(t, d["api"], fileBodySecret) != readFile(t, d["body"], fileBodySecret) {
		t.Error("a shared secret differs between its two processes")
	}
	if a, b, c, e := readFile(t, d["api"], fileServiceSecret), readFile(t, d["api"], fileWorkerSecret+"_withings"), readFile(t, d["api"], fileBodySecret), readFile(t, d["api"], fileWorkerSecret+"_strengthlevel"); a == b || b == c || a == c || e == a || e == b || e == c {
		t.Error("every door, and each provider's workers, must have a secret of their own")
	}
	// Isolation: each process gets only what it needs.
	for dir, banned := range map[string][]string{
		"web":    {fileWorkerSecret, fileBodySecret, fileBodyTokenKey, fileBodyTokenPub},
		"worker": {fileServiceSecret, fileBodySecret, fileBodyTokenKey, fileBodyTokenPub},
		"body":   {fileServiceSecret, fileWorkerSecret, fileBodyTokenKey},
	} {
		for _, n := range banned {
			if _, err := os.Stat(filepath.Join(d[dir], n)); err == nil {
				t.Errorf("%s/%s must not exist", dir, n)
			}
		}
	}
	if pub := readFile(t, d["body"], fileBodyTokenPub); pub == "" || pub == readFile(t, d["api"], fileBodyTokenKey) {
		t.Error("the body service must get the public key, never the private one")
	}
	for dir, names := range map[string][]string{
		"api":    {fileServiceSecret, fileMTLSKey, fileBodyMTLSKey, fileBodyTokenKey},
		"web":    {fileMTLSKey},
		"worker": {fileMTLSKey},
		"body":   {fileMTLSKey, fileBodyTokenPub},
	} {
		for _, n := range names {
			if got := mode(t, d[dir], n); got != 0o400 {
				t.Errorf("%s/%s mode %o, want 0400", dir, n, got)
			}
		}
	}
	// The api's server key is for the api only; web and workers hold a client key.
	if readFile(t, d["api"], fileMTLSKey) == readFile(t, d["web"], fileMTLSKey) {
		t.Error("the web process must not get the api's private key")
	}
	// The web process and the workers have a client certificate each (the same CA signs both), and
	// every provider's workers hold the worker one.
	if readFile(t, d["web"], fileMTLSKey) == readFile(t, d["worker"], fileMTLSKey) || readFile(t, d["web"], fileMTLSCert) == readFile(t, d["worker"], fileMTLSCert) {
		t.Error("web and workers share one client certificate: a worker's must not open the web process's door")
	}
	if readFile(t, d["worker"], fileMTLSCert) != readFile(t, d["workersl"], fileMTLSCert) || readFile(t, d["web"], fileMTLSCA) != readFile(t, d["worker"], fileMTLSCA) {
		t.Error("the workers' directories differ in certificate or CA")
	}
	// Each link has a CA of its own.
	if readFile(t, d["api"], fileMTLSCA) == readFile(t, d["body"], fileMTLSCA) {
		t.Error("the web link and the body link must not share a CA")
	}
	// The gateway gets its secret, its client certificate and the CA of the api's certificate, and no other secret.
	if readFile(t, d["api"], fileYowSecret) != readFile(t, d["yow"], fileYowSecret) {
		t.Error("the yow secret differs between the api and the gateway")
	}
	if y := readFile(t, d["api"], fileYowSecret); y == readFile(t, d["api"], fileServiceSecret) || y == readFile(t, d["api"], fileBodySecret) ||
		y == readFile(t, d["api"], fileWorkerSecret+"_withings") || y == readFile(t, d["api"], fileWorkerSecret+"_strengthlevel") {
		t.Error("the yow secret must differ from every other door's")
	}
	for _, n := range []string{fileServiceSecret, fileWorkerSecret, fileBodySecret, fileBodyTokenKey, fileBodyTokenPub, fileValkeyURL, "dsn", "encryption_key", fileBodyMTLSKey} {
		if _, err := os.Stat(filepath.Join(d["yow"], n)); err == nil {
			t.Errorf("yow/%s must not exist", n)
		}
	}
	for _, n := range []string{fileYowSecret, fileMTLSKey} {
		if got := mode(t, d["yow"], n); got != 0o400 {
			t.Errorf("yow/%s mode %o, want 0400", n, got)
		}
	}
	if readFile(t, d["yow"], fileMTLSCA) != readFile(t, d["web"], fileMTLSCA) {
		t.Error("the gateway must check the api's certificate against the CA that signed it")
	}
	if readFile(t, d["api"], fileYowMTLSCA) == readFile(t, d["api"], fileMTLSCA) {
		t.Error("the gateway link needs a CA of its own")
	}
	// Leftover temporary files are never left behind.
	for _, dir := range d {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				t.Errorf("%s/%s left behind", dir, e.Name())
			}
		}
	}
}

// The certificates it writes are the ones the processes load, and they work together.
func TestSecretsInitCertificatesWork(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	p := func(dir, name string) string { return filepath.Join(d[dir], name) }
	if _, err := mtls.ServerConfig(p("api", fileMTLSCert), p("api", fileMTLSKey), p("api", fileMTLSCA)); err != nil {
		t.Errorf("api server: %v", err)
	}
	if _, err := mtls.ClientConfig(p("web", fileMTLSCA), p("web", fileMTLSCert), p("web", fileMTLSKey), "api"); err != nil {
		t.Errorf("web client: %v", err)
	}
	// The api trusts the clients of the web link and of the gateway's link; each client is accepted by it.
	if _, err := mtls.ServerConfig(p("api", fileMTLSCert), p("api", fileMTLSKey), p("api", fileMTLSClientCA)); err != nil {
		t.Errorf("api server with both client CAs: %v", err)
	}
	if _, err := mtls.ClientConfig(p("yow", fileMTLSCA), p("yow", fileMTLSCert), p("yow", fileMTLSKey), "api"); err != nil {
		t.Errorf("yow client: %v", err)
	}
	if got := readFile(t, d["api"], fileMTLSClientCA); !strings.Contains(got, readFile(t, d["api"], fileMTLSCA)) || !strings.Contains(got, readFile(t, d["api"], fileYowMTLSCA)) {
		t.Error("mtls_client_ca does not hold both CAs")
	}
	if _, err := mtls.ServerConfig(p("body", fileMTLSCert), p("body", fileMTLSKey), p("body", fileMTLSCA)); err != nil {
		t.Errorf("body server: %v", err)
	}
	if _, err := mtls.ClientConfig(p("api", fileBodyMTLSCA), p("api", fileBodyMTLSCert), p("api", fileBodyMTLSKey), "body"); err != nil {
		t.Errorf("api client of the body service: %v", err)
	}
}

// A second run keeps every password, key and shared secret, and replaces the certificates.
func TestSecretsInitKeepsSecretsAndRenewsCertificates(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	keptHost := []string{"db_admin_password", "db_password", "dsn", "encryption_key", "body_db_password", "body_dsn", "body_encryption_key", "valkey_password"}
	before := map[string]string{}
	for _, n := range keptHost {
		before["host/"+n] = readFile(t, d["host"], n)
	}
	for dir, names := range map[string][]string{
		"api": {fileServiceSecret, fileWorkerSecret + "_withings", fileWorkerSecret + "_strengthlevel", fileBodySecret, fileBodyTokenKey, fileValkeyURL},
		"web": {fileServiceSecret}, "worker": {fileWorkerSecret}, "workersl": {fileWorkerSecret}, "body": {fileBodySecret, fileBodyTokenPub},
	} {
		for _, n := range names {
			before[dir+"/"+n] = readFile(t, d[dir], n)
		}
	}
	oldCA, oldKey := readFile(t, d["api"], fileMTLSCA), readFile(t, d["web"], fileMTLSKey)

	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	for k, v := range before {
		dir, name, _ := strings.Cut(k, "/")
		if got := readFile(t, d[dir], name); got != v {
			t.Errorf("%s changed on the second run", k)
		}
	}
	if readFile(t, d["api"], fileMTLSCA) == oldCA || readFile(t, d["web"], fileMTLSKey) == oldKey {
		t.Error("the certificates must be new at every run")
	}
	// And the new set still works together.
	p := func(dir, name string) string { return filepath.Join(d[dir], name) }
	if _, err := mtls.ClientConfig(p("web", fileMTLSCA), p("web", fileMTLSCert), p("web", fileMTLSKey), "api"); err != nil {
		t.Errorf("renewed web client: %v", err)
	}
}

// A password put there by hand is used, and the connection string follows it.
func TestSecretsInitUsesPasswordsThatExist(t *testing.T) {
	o, d := testInit(t)
	if err := os.MkdirAll(d["host"], 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d["host"], "db_password"), []byte("handmade\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, d["host"], "dsn"); !strings.Contains(got, "dexafix:handmade@db") {
		t.Errorf("dsn %q", got)
	}
}

func TestSecretsInitRefusesBadInput(t *testing.T) {
	o, _ := testInit(t)
	o.hostDir = ""
	if err := o.run(); err == nil {
		t.Error("--host-dir is required")
	}
	o, _ = testInit(t)
	o.apiDir = ""
	if err := o.run(); err == nil {
		t.Error("the other directories need --api-dir")
	}
	// Two doors with one secret are refused instead of quietly opening each other's door.
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	same := readFile(t, d["api"], fileServiceSecret) + "\n"
	replaceFile(t, filepath.Join(d["api"], fileWorkerSecret+"_withings"), same, 0o400)
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("equal secrets must be refused, got %v", err)
	}
	// So are two providers' workers with one secret: one compromised worker would open both.
	o, d = testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	other := readFile(t, d["api"], fileWorkerSecret+"_withings") + "\n"
	replaceFile(t, filepath.Join(d["api"], fileWorkerSecret+"_strengthlevel"), other, 0o400)
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("one secret for two providers must be refused, got %v", err)
	}
	// The service and body secrets must differ too.
	o, d = testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	replaceFile(t, filepath.Join(d["api"], fileBodySecret), readFile(t, d["api"], fileServiceSecret)+"\n", 0o400)
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Errorf("service and body secrets that are equal must be refused, got %v", err)
	}
	for _, bad := range [][]string{{"withings="}, {"nosuch=/x"}, {"withings=/a", "withings=/b"}} {
		if _, err := parseWorkerDirs(bad); err == nil {
			t.Errorf("--worker-dir %v must be refused", bad)
		}
	}
	for _, bad := range []string{"x", "568:x", "-1"} {
		if _, _, err := parseOwner(bad); err == nil {
			t.Errorf("--chown %q must be refused", bad)
		}
	}
	if u, g, err := parseOwner("568"); err != nil || u != 568 || g != 568 {
		t.Errorf("parseOwner(568) = %d %d %v", u, g, err)
	}
}

func asEuid(t *testing.T, uid int) {
	t.Helper()
	prev := initEuid
	initEuid = func() int { return uid }
	t.Cleanup(func() { initEuid = prev })
}

// Init runs as 568:568. If something would need a chown or chmod it cannot do, it stops and says
// what to do, instead of a bare "permission denied".
func TestSecretsInitExplainsWhenRootIsNeeded(t *testing.T) {
	o, _ := testInit(t)
	o.uid, o.gid = 568, 568
	denied := &fs.PathError{Op: "open", Path: "/secrets/host/x", Err: fs.ErrPermission}

	asEuid(t, 568)
	err := o.explain(denied)
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("the original error must stay: %v", err)
	}
	for _, want := range []string{"permission denied", "docker compose run --rm --user 0:0 init", "chown -R 568:568 ./secrets", "chmod 700 ./secrets", "init runs as 568:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the advice lacks %q:\n%v", want, err)
		}
	}

	// Anything else is not about rights and is passed on as it is.
	other := errors.New("disk full")
	if got := o.explain(other); got != other {
		t.Errorf("an unrelated error was changed: %v", got)
	}
	if o.explain(nil) != nil {
		t.Error("no error must stay no error")
	}
	// Root has the rights: a permission error there is something else (a read-only mount, say).
	asEuid(t, 0)
	if got := o.explain(denied); got != error(denied) {
		t.Errorf("as root the error must not be turned into advice: %v", got)
	}
}

// For real, where the file system can say no: a folder init has to make inside one it may not write
// to. (A folder it owns it can always make writable again, so that is not a case for root.)
func TestSecretsInitStopsWithAdviceInAFolderItMayNotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anywhere")
	}
	o, _ := testInit(t)
	locked := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(locked, 0o500); err != nil { // there, but nobody can make anything in it
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o700) })
	o.hostDir = filepath.Join(locked, "host")
	err := o.run()
	if err == nil || !strings.Contains(err.Error(), "--user 0:0") || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("want the permission error with the advice, got %v", err)
	}
}

// A folder it owns, init makes writable again by itself: no root needed for that.
func TestSecretsInitRepairsTheModeOfAFolderItOwns(t *testing.T) {
	o, dirs := testInit(t)
	if err := os.MkdirAll(dirs["host"], 0o500); err != nil { // read-only, but ours
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dirs["host"], 0o700) })
	if err := o.run(); err != nil {
		t.Fatalf("the owner of the folder can make it writable: %v", err)
	}
	if fi, _ := os.Stat(dirs["host"]); fi.Mode().Perm() != 0o700 {
		t.Errorf("host directory mode %v", fi.Mode().Perm())
	}
}

// Run as root once, init gives the folders and the files to the owner of the containers, so that
// every later run can be that owner.
func TestSecretsInitAsRootGivesTheFoldersToTheOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("giving files to somebody else needs root")
	}
	o, dirs := testInit(t)
	o.uid, o.gid = 12345, 12345
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	owner := func(path string) (int, int) {
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		st := fi.Sys().(*syscall.Stat_t)
		return int(st.Uid), int(st.Gid)
	}
	// The folders for a reverse proxy are inside the host directory.
	dirs["proxy/web"], dirs["proxy/yow"], dirs["proxy/wsm02"] = filepath.Join(dirs["host"], "proxy", "web"), filepath.Join(dirs["host"], "proxy", "yow"), filepath.Join(dirs["host"], "proxy", "wsm02")
	for _, p := range o.deviceDirs()[1:] { // the first only holds folders
		dirs[strings.TrimPrefix(p, dirs["host"]+"/")] = p
	}
	for name, dir := range dirs {
		if u, g := owner(dir); u != 12345 || g != 12345 {
			t.Errorf("directory %s belongs to %d:%d", name, u, g)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) == 0 {
			t.Fatalf("%s: %v (%d files)", name, err, len(entries))
		}
		for _, e := range entries {
			if u, g := owner(filepath.Join(dir, e.Name())); u != 12345 || g != 12345 {
				t.Errorf("%s/%s belongs to %d:%d", name, e.Name(), u, g)
			}
		}
	}
	// The host files stay readable by everyone and the folder private, as before.
	if m := mode(t, dirs["host"], "encryption_key"); m != 0o444 {
		t.Errorf("host file mode %v", m)
	}
	if fi, _ := os.Stat(dirs["host"]); fi.Mode().Perm() != 0o700 {
		t.Errorf("host directory mode %v", fi.Mode().Perm())
	}
	// A second run changes nothing it should not: the encryption key is kept.
	before := readFile(t, dirs["host"], "encryption_key")
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dirs["host"], "encryption_key") != before {
		t.Error("the encryption key was replaced")
	}
}

// Not root, init does not try to give anything away: it only reads and writes what it may.
func TestSecretsInitAsTheOwnerNeedsNoRights(t *testing.T) {
	o, dirs := testInit(t)
	o.uid, o.gid = os.Getuid(), os.Getgid() // already the owner of what it makes
	asEuid(t, 568)
	if err := o.run(); err != nil {
		t.Fatalf("running as the owner must work: %v", err)
	}
	if got := readFile(t, dirs["host"], "encryption_key"); got == "" {
		t.Error("no encryption key")
	}
}

// A plain --worker-dir is the older form: one directory for all workers, with one secret that opens
// every provider. It still works (the api process reads that secret as a legacy file).
func TestSecretsInitStillTakesAPlainWorkerDir(t *testing.T) {
	o, d := testInit(t)
	o.workerDirs = nil
	o.legacyWorkerDir = d["worker"]
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	api, worker := readFile(t, d["api"], fileWorkerSecret), readFile(t, d["worker"], fileWorkerSecret)
	if api == "" || api != worker {
		t.Fatalf("api %q, worker %q", api, worker)
	}
	for _, other := range []string{fileServiceSecret, fileBodySecret, fileWorkerSecret + "_withings"} {
		if got, _ := existing(d["api"], other); got == api {
			t.Errorf("the legacy secret equals %s", other)
		}
	}
	for _, name := range []string{fileMTLSCA, fileMTLSCert, fileMTLSKey} {
		if readFile(t, d["worker"], name) == "" {
			t.Errorf("no %s in the worker directory", name)
		}
	}
	// And through the command line.
	root := t.TempDir()
	dir := func(n string) string { return filepath.Join(root, n) }
	if _, _, err := run(t, "secrets", "init", "--host-dir", dir("host"), "--api-dir", dir("api"), "--worker-dir", dir("w")); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dir("w"), fileWorkerSecret) != readFile(t, dir("api"), fileWorkerSecret) {
		t.Error("the plain directory did not get the secret")
	}
	if _, _, err := run(t, "secrets", "init", "--host-dir", dir("host"), "--api-dir", dir("api"), "--worker-dir", dir("w"), "--worker-dir", dir("w2")); err == nil {
		t.Error("two plain directories were accepted")
	}
}

// The gateway is optional: without its directory the api still gets the secret and the CAs.
func TestSecretsInitWorksWithoutAGatewayDirectory(t *testing.T) {
	o, d := testInit(t)
	o.yowDir = ""
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, d["api"], fileYowSecret) == "" || readFile(t, d["api"], fileMTLSClientCA) == "" {
		t.Error("the api directory lacks the yow files")
	}
	if _, err := os.Stat(d["yow"]); err == nil {
		t.Error("a directory was made for the gateway")
	}
}

// A gateway secret that equals another door's is refused, as the others are.
func TestSecretsInitRefusesAGatewaySecretThatIsAnotherDoors(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	replaceFile(t, filepath.Join(d["api"], fileYowSecret), readFile(t, d["api"], fileServiceSecret)+"\n", 0o400)
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "yow") {
		t.Errorf("got %v", err)
	}
}
