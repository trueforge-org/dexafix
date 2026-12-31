package cmd

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

// `dexafix secrets init` makes everything the Compose deployment (deploy/docker-compose.yaml)
// needs: the database passwords and connection strings, the encryption keys, the shared secrets of
// the three doors (web, workers, body), the token signing key pair and the mutual TLS certificates
// of both internal links. It replaced the shell script that used to do this, and runs as the `init` container.
//
// What it makes falls into three groups:
//
//   - Kept for good (--host-dir): the database passwords, the connection strings and the two
//     encryption keys, and the deployment's own CA (ca_key, ca_cert). They are created only when
//     missing, because losing an encryption key makes the data unreadable, and a new CA must be
//     trusted again on every device. They live on the host, so `docker compose down -v` cannot
//     delete them. The CA's private key leaves this directory for nobody.
//   - Kept once (the per-process directories): the service, worker and body secrets and the body
//     token signing key. The running processes read them at start, so they are not changed behind
//     their back. The api directory is the source of truth; the other directories get a copy.
//   - Made again at every run: the mutual TLS certificates. The CA's key is thrown away at once, so
//     a stolen leaf cannot be renewed and the whole set can be replaced by running init again; the
//     processes read changed files within 30 seconds.
//
// The web, YOW and WSM02 certificates, which that kept CA issues, are in between: they stay until
// their names or the CA change or half of their validity is over (issuePublic). The host directory
// gets a copy of the three, for a reverse proxy that ends TLS itself (proxyDir).
//
// The host directory also gets a certificate for each device that could verify this server, with the
// CA such a device would trust (secrets_init_devices.go). The api gets the CA certificates (device_cas).
//
// A file is replaced atomically (written beside it, then renamed), so a process never reads half a
// file.

// Who runs it. The Compose file starts init as 568:568, the user of the other containers, so it
// needs no extra rights. Changing the owner or the mode of something that belongs to somebody else
// takes root, and init then stops and says so (needsRoot) instead of failing with a bare "permission
// denied". Run as root once (docker compose run --rm --user 0:0 init), it hands the folders it
// uses to the --chown owner, and every later run as that owner has nothing left to change.
var initEuid = os.Geteuid

// Names of the files in the per-process directories. The Compose file points the *_FILE variables
// at them.
const (
	fileServiceSecret = "service_secret"
	fileWorkerSecret  = "worker_secret" // in a worker's directory; "worker_secret_<provider>" in the api directory
	fileBodySecret    = "body_secret"
	fileBodyTokenKey  = "body_token_key"
	fileBodyTokenPub  = "body_token_pub"
	fileValkeyURL     = "valkey_url"
	fileMTLSCA        = "mtls_ca"
	fileMTLSCert      = "mtls_cert"
	fileMTLSKey       = "mtls_key"
	fileBodyMTLSCA    = "body_mtls_ca"
	fileBodyMTLSCert  = "body_mtls_cert"
	fileBodyMTLSKey   = "body_mtls_key"
	fileYowSecret     = "yow_secret"
	fileYowMTLSCA     = "yow_mtls_ca"    // in the api directory: the CA of the gateway's client certificate
	fileMTLSClientCA  = "mtls_client_ca" // in the api directory: the CAs of every client of its internal listener
	fileCACert        = "ca_cert"        // the deployment's own CA, in the host and api directories
	fileCAKey         = "ca_key"         // its private key, in the host directory and nowhere else
	fileWebTLSCert    = "web_tls_cert"
	fileWebTLSKey     = "web_tls_key"
	fileYowTLSCert    = "yow_tls_cert"
	fileYowTLSKey     = "yow_tls_key"
	fileWsm02TLSCert  = "wsm02_tls_cert"
	fileWsm02TLSKey   = "wsm02_tls_key"
	fileDeviceCAs     = "device_cas" // in the api directory: the certificates of the devices' own CAs
)

// The copies for a reverse proxy, in the host directory: one folder per certificate, because a proxy
// has to mount the folder (a file that is mounted by itself stays the old one after a renewal, as
// writeAtomic replaces it) and may get one without the other. The names are what Nginx Proxy Manager
// and most other proxies use.
const (
	dirProxy      = "proxy"
	dirProxyWeb   = "web"
	dirProxyYow   = "yow"
	dirProxyWsm02 = "wsm02"
	fileProxyCert = "fullchain.pem"
	fileProxyKey  = "privkey.pem"
)

type initOptions struct {
	hostDir                 string // persistent secrets, to back up
	apiDir, webDir, bodyDir string // one per process; empty skips that process
	yowDir                  string // the YOW gateway: yow_secret, its client certificate and the CA of the api's certificate
	// workerDirs holds one directory per provider's workers, so that the workers of one provider
	// can read the secret of that provider only. A provider without a directory is skipped.
	workerDirs map[string]string
	// legacyWorkerDir is a plain --worker-dir (before the directories were per provider): one
	// directory for all workers, with the single worker_secret that opens every provider (the api
	// process reads it as a legacy --worker-secret-file).
	legacyWorkerDir string
	// The containers that are not DexaFix get a directory of their own too, with only what each needs:
	// the database (its superuser's password), the one-shot db-setup (the administrator's connection
	// string and the two role passwords) and Valkey (its password).
	dbDir, dbsetupDir, valkeyDir string
	dbHost, valkeyHost           string
	apiNames, bodyNames          []string
	webNames, yowNames           []string            // what the certificates for browsers and for scales are for
	wsm02Names                   []string            // what the certificate for the Withings Sleep mat is for
	deviceNames                  map[string][]string // per model, the host names its certificate is for (--device-name)
	validity                     time.Duration
	uid, gid                     int // owner of the files in the process directories; -1 leaves them
	log                          io.Writer
}

// proxyDir is the folder of one certificate for a reverse proxy.
func (o initOptions) proxyDir(name string) string { return filepath.Join(o.hostDir, dirProxy, name) }

// workerDirList lists the workers' directories, in a stable order.
func (o initOptions) workerDirList() []string {
	var out []string
	for _, name := range builtin.Names() {
		if d := o.workerDirs[name]; d != "" {
			out = append(out, d)
		}
	}
	return out
}

func (o initOptions) say(format string, a ...any) {
	if o.log != nil {
		fmt.Fprintf(o.log, format+"\n", a...)
	}
}

// writeAtomic puts content in dir/name with the mode (and owner, if set), replacing what is there
// without ever leaving a half-written file.
func (o initOptions) writeAtomic(dir, name, content string, mode os.FileMode, chown bool) error {
	tmp, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op after the rename
	// Write, set the mode and close; the first error is the one that counts.
	_, err = tmp.WriteString(content)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if chown && o.uid >= 0 {
		if err := os.Chown(tmp.Name(), o.uid, o.gid); err != nil {
			return fmt.Errorf("give %s to %d:%d: %w", name, o.uid, o.gid, err)
		}
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

// existing returns the trimmed content of dir/name, or "" if there is no such file.
func existing(dir, name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// keep returns the value in dir/name, making it with gen first if there is none. host files are
// readable by everyone (the containers run as other users and a bind-mounted secret keeps the
// host's mode; the directory stays private); the others are for their owner only.
func (o initOptions) keep(dir, name string, host bool, gen func() string) (string, error) {
	v, err := existing(dir, name)
	if err != nil {
		return "", err
	}
	if v != "" {
		o.say("kept      %s", filepath.Join(dir, name))
		return v, nil
	}
	v = gen()
	mode := os.FileMode(0o400)
	if host {
		mode = 0o444
	}
	if err := o.writeAtomic(dir, name, v+"\n", mode, true); err != nil {
		return "", err
	}
	o.say("created   %s", filepath.Join(dir, name))
	return v, nil
}

func (o initOptions) put(dir, name, content string) error {
	if err := o.writeAtomic(dir, name, strings.TrimSpace(content)+"\n", 0o400, true); err != nil {
		return err
	}
	o.say("replaced  %s", filepath.Join(dir, name))
	return nil
}

// share puts value in dir/name unless it is already there, so a file that a process has open is not
// replaced for nothing. An empty dir skips it.
func (o initOptions) share(dir, name, value string) error {
	if dir == "" {
		return nil
	}
	if got, err := existing(dir, name); err != nil {
		return err
	} else if got == value {
		o.say("kept      %s", filepath.Join(dir, name))
		return nil
	}
	return o.put(dir, name, value)
}

// hostValue reads a value made in the host directory.
func (o initOptions) hostValue(name string) string {
	// Cannot fail: keep read or made every file that is read here a moment ago.
	return must.Value(existing(o.hostDir, name))
}

// run makes everything. A permission error while not root means that an owner or a mode would have
// to change: it is reported with the way out.
func (o initOptions) run() error { return o.explain(o.makeAll()) }

// explain adds the way out to a permission error that init, not being root, cannot fix itself.
func (o initOptions) explain(err error) error {
	if err != nil && errors.Is(err, fs.ErrPermission) && initEuid() != 0 {
		return o.needsRoot(err)
	}
	return err
}

func (o initOptions) needsRoot(err error) error {
	owner := "568:568"
	if o.uid >= 0 {
		owner = fmt.Sprintf("%d:%d", o.uid, o.gid)
	}
	return fmt.Errorf(`%w

init runs as %d:%d and may not change the owner or the permissions of this folder. Do one of these, once:
  - Run init as root this one time. It gives the folders to %s, so later runs (a plain
    docker compose up) work as %s again and need no root:
        docker compose run --rm --user 0:0 init
  - Or prepare the folder on the host yourself:
        sudo chown -R %s ./secrets && sudo chmod 700 ./secrets
    (a volume that an earlier version made may need the same: run init as root once.)`,
		err, initEuid(), os.Getegid(), owner, owner, owner)
}

// private gives a directory mode 0700. Root in the Compose container has no FOWNER capability, so it
// may change the mode of its own folders only: it takes a folder that somebody else owns first, and
// adopt gives it away again. Without --chown the folder keeps its owner.
func (o initOptions) private(dir string) error {
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() == 0o700 {
		return err
	}
	if o.uid >= 0 && initEuid() == 0 {
		if err := os.Chown(dir, 0, -1); err != nil {
			return fmt.Errorf("take %s to change its mode: %w", dir, err)
		}
	}
	return os.Chmod(dir, 0o700)
}

// adopt hands a directory and the files in it to the --chown owner, when init is root. Without it, a
// later run as that owner could not write there: a bind-mounted ./secrets belongs to root, and so does
// a volume that an earlier version made. Not root, it does nothing: whatever is wrong shows up as a
// permission error and run explains it.
func (o initOptions) adopt(dir string) error {
	if dir == "" || o.uid < 0 || initEuid() != 0 {
		return nil
	}
	entries, readErr := os.ReadDir(dir) // its error is reported after the folder itself was given away
	// The folder first, then the files in it (not folders, not links).
	type item struct{ path, label string }
	items := []item{{dir, dir}}
	for _, e := range entries {
		if !e.IsDir() && e.Type()&fs.ModeSymlink == 0 {
			items = append(items, item{filepath.Join(dir, e.Name()), e.Name()})
		}
	}
	for _, it := range items {
		if err := os.Chown(it.path, o.uid, o.gid); err != nil {
			return fmt.Errorf("give %s to %d:%d: %w", it.label, o.uid, o.gid, err)
		}
	}
	return readErr
}

func (o initOptions) makeAll() error {
	if o.hostDir == "" {
		return errors.New("--host-dir is required: the directory for the passwords and keys you must back up")
	}
	others := o.webDir != "" || len(o.workerDirs) > 0 || o.legacyWorkerDir != "" || o.bodyDir != "" || o.yowDir != ""
	if others && o.apiDir == "" {
		return errors.New("--api-dir is required with the other process directories: it holds the secrets they share")
	}
	dirs := append([]string{o.hostDir, o.apiDir, o.webDir, o.bodyDir, o.yowDir, o.dbDir, o.dbsetupDir, o.valkeyDir, o.legacyWorkerDir}, o.workerDirList()...)
	if o.apiDir != "" { // without it no certificates are issued
		dirs = append(dirs, filepath.Join(o.hostDir, dirProxy), o.proxyDir(dirProxyWeb), o.proxyDir(dirProxyYow), o.proxyDir(dirProxyWsm02))
		dirs = append(dirs, o.deviceDirs()...)
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		// As root: give the folder to the owner the containers run as, so that init itself can run as
		// that owner from now on. (The files that are made later are given to it one by one.)
		err := os.MkdirAll(d, 0o700)
		// The files in the host directory can be read by anybody (see keep), so the directory is what
		// keeps them private. Before it is given away: see private.
		if err == nil && d == o.hostDir {
			err = o.private(d)
		}
		if err == nil {
			err = o.adopt(d)
		}
		if err != nil {
			return err
		}
	}

	// ---- kept for good: the host directory ----
	randomHex := newServiceSecret
	// valkey_password is made whether or not Valkey is used (it is optional): it costs nothing, and
	// turning Valkey on later then needs no second run.
	for _, name := range []string{"db_admin_password", "db_password", "encryption_key", "body_db_password", "body_encryption_key", "valkey_password"} {
		if _, err := o.keep(o.hostDir, name, true, randomHex); err != nil {
			return err
		}
	}
	// The passwords are hex, so they are safe inside a URL. The connection strings are made from
	// the passwords on disk, so they stay right if a password was put there by hand.
	dsn := func(file, user, query string) func() string {
		return func() string {
			pw := must.Value(existing(o.hostDir, file)) // the password file was made or read just above
			return fmt.Sprintf("postgres://%s:%s@%s:5432/dexafix?%ssslmode=disable", user, pw, o.dbHost, query)
		}
	}
	if _, err := o.keep(o.hostDir, "dsn", true, dsn("db_password", "dexafix", "")); err != nil {
		return err
	}
	if _, err := o.keep(o.hostDir, "body_dsn", true, dsn("body_db_password", "dexafix_body", "search_path=body&")); err != nil {
		return err
	}

	// ---- copies for the containers that are not DexaFix processes, and the database secrets of the two that are ----
	// The password files are the source: a password put there by hand is what the others get.
	adminPW := o.hostValue("db_admin_password")
	if err := o.share(o.dbDir, "db_admin_password", adminPW); err != nil {
		return err
	}
	if o.valkeyDir != "" {
		if err := o.share(o.valkeyDir, "valkey_password", o.hostValue("valkey_password")); err != nil {
			return err
		}
	}
	if o.dbsetupDir != "" {
		// The administrator is the image's default superuser, "postgres". db-setup connects to the
		// maintenance database and makes the rest (sqlstore.Provision).
		if err := o.share(o.dbsetupDir, "admin_dsn", fmt.Sprintf("postgres://postgres:%s@%s:5432/postgres?sslmode=disable", adminPW, o.dbHost)); err != nil {
			return err
		}
		for _, name := range []string{"db_password", "body_db_password"} {
			if err := o.share(o.dbsetupDir, name, o.hostValue(name)); err != nil {
				return err
			}
		}
	}

	ca, caPEM, err := o.publicCA()
	if err != nil {
		return err
	}
	if o.apiDir == "" {
		return nil
	}
	if err := o.issuePublic(ca, caPEM); err != nil {
		return err
	}
	if err := o.issueDevices(ca, caPEM); err != nil {
		return err
	}

	// The api and body processes read their connection string and encryption key from their own
	// volume, so Compose needs no host file at all before the first `up`.
	for _, c := range []struct{ dir, name string }{
		{o.apiDir, "dsn"}, {o.apiDir, "encryption_key"},
		{o.bodyDir, "body_dsn"}, {o.bodyDir, "body_encryption_key"},
	} {
		if c.dir == "" {
			continue
		}
		if err := o.share(c.dir, c.name, o.hostValue(c.name)); err != nil {
			return err
		}
	}

	// ---- kept once: the secrets the processes share, with the api directory as the source ----
	service, err := o.keep(o.apiDir, fileServiceSecret, false, randomHex)
	if err != nil {
		return err
	}
	// One secret per provider: the workers of a provider get theirs and no other.
	workers := map[string]string{}
	for _, name := range builtin.Names() {
		if workers[name], err = o.keep(o.apiDir, fileWorkerSecret+"_"+name, false, randomHex); err != nil {
			return err
		}
	}
	bodySecret, err := o.keep(o.apiDir, fileBodySecret, false, randomHex)
	if err != nil {
		return err
	}
	tokenKey, err := o.keep(o.apiDir, fileBodyTokenKey, false, func() string {
		_, _, priv := bodyapi.GenerateKey()
		return bodyapi.EncodePrivateKey(priv)
	})
	if err != nil {
		return err
	}
	yowSecret, err := o.keep(o.apiDir, fileYowSecret, false, randomHex)
	if err != nil {
		return err
	}
	// The URL of the optional Valkey server, with the password in it, for the api process only. It is
	// made from the password on disk, so it stays right if a password was put there by hand.
	if err := o.put(o.apiDir, fileValkeyURL, fmt.Sprintf("redis://:%s@%s:6379/0", o.hostValue("valkey_password"), o.valkeyHost)); err != nil {
		return err
	}
	legacy := ""
	if o.legacyWorkerDir != "" {
		if legacy, err = o.keep(o.apiDir, fileWorkerSecret, false, randomHex); err != nil {
			return err
		}
	}
	distinct := map[string]bool{service: true, bodySecret: true, yowSecret: true}
	want := 3
	if legacy != "" {
		distinct[legacy] = true
		want = 4
	}
	if len(distinct) != want {
		return errors.New("the service, worker, body and yow secrets must all differ: they open different doors; delete the duplicates and run init again")
	}
	for _, w := range workers {
		if distinct[w] {
			return errors.New("the service, worker, body and yow secrets must all differ, and so must the secrets of two providers' workers: they open different doors; delete the duplicates and run init again")
		}
		distinct[w] = true
	}
	copies := []struct{ dir, name, value string }{
		{o.webDir, fileServiceSecret, service},
		{o.bodyDir, fileBodySecret, bodySecret},
		{o.yowDir, fileYowSecret, yowSecret},
	}
	if o.legacyWorkerDir != "" {
		copies = append(copies, struct{ dir, name, value string }{o.legacyWorkerDir, fileWorkerSecret, legacy})
	}
	for name, dir := range o.workerDirs {
		copies = append(copies, struct{ dir, name, value string }{dir, fileWorkerSecret, workers[name]})
	}
	for _, c := range copies {
		if err := o.share(c.dir, c.name, c.value); err != nil {
			return err
		}
	}
	if o.bodyDir != "" {
		// The body service gets the public key only: it can check a token, never make one.
		priv, err := bodyapi.ParsePrivateKey(tokenKey)
		if err != nil {
			return err
		}
		if err := o.put(o.bodyDir, fileBodyTokenPub, bodyapi.EncodePublicKey(priv.Public().(ed25519.PublicKey))); err != nil {
			return err
		}
	}

	// ---- made again every time: the certificates of the two internal links ----
	web, err := mtls.GenerateRoles(o.apiNames, "DexaFix api", o.validity)
	if err != nil {
		return err
	}
	type pemFile struct{ dir, name, content string }
	files := []pemFile{
		{o.apiDir, fileMTLSCA, web.CA}, {o.apiDir, fileMTLSCert, web.ServerCert}, {o.apiDir, fileMTLSKey, web.ServerKey},
	}
	// The web process and the workers each get a client certificate of their own, from the same CA:
	// the role is in the certificate, so the api process does not open the web process's door to a
	// worker's certificate or the workers' door to the web process's, whatever secrets they hold.
	clientFiles := func(dir string, p mtls.ClientPair) {
		if dir != "" {
			files = append(files, pemFile{dir, fileMTLSCA, web.CA}, pemFile{dir, fileMTLSCert, p.Cert}, pemFile{dir, fileMTLSKey, p.Key})
		}
	}
	clientFiles(o.webDir, web.Roles[mtls.RoleWeb])
	for _, d := range o.workerDirList() {
		clientFiles(d, web.Roles[mtls.RoleWorker])
	}
	clientFiles(o.legacyWorkerDir, web.Roles[mtls.RoleWorker])
	if o.bodyDir != "" {
		// The link to the body service has a CA of its own: a certificate of one link opens nothing
		// of the other.
		body := must.Value(mtls.GenerateValid(o.bodyNames, "DexaFix body", "DexaFix api", o.validity)) // the same validity worked for the other link
		files = append(files,
			pemFile{o.bodyDir, fileMTLSCA, body.CA}, pemFile{o.bodyDir, fileMTLSCert, body.ServerCert}, pemFile{o.bodyDir, fileMTLSKey, body.ServerKey},
			pemFile{o.apiDir, fileBodyMTLSCA, body.CA}, pemFile{o.apiDir, fileBodyMTLSCert, body.ClientCert}, pemFile{o.apiDir, fileBodyMTLSKey, body.ClientKey})
	}
	// The gateway's link has a CA of its own too, and a client certificate with the yow role. The api
	// process trusts the CA of the web link and this one for its client certificates; the gateway
	// checks the api's certificate against the web link's CA, which signed it.
	yow := must.Value(mtls.GenerateRoles(o.apiNames, "DexaFix yow link", o.validity)) // the same validity worked for the other link
	yowPair := yow.Roles[mtls.RoleYow]
	files = append(files,
		pemFile{o.apiDir, fileYowMTLSCA, yow.CA}, pemFile{o.apiDir, fileMTLSClientCA, web.CA + yow.CA},
		pemFile{o.yowDir, fileMTLSCA, web.CA}, pemFile{o.yowDir, fileMTLSCert, yowPair.Cert}, pemFile{o.yowDir, fileMTLSKey, yowPair.Key})
	for _, f := range files {
		if f.dir == "" {
			continue
		}
		if err := o.put(f.dir, f.name, f.content); err != nil {
			return err
		}
	}
	return nil
}

// publicCA returns the deployment's own CA and its certificate, making it when the host directory
// has none. One that exists is never replaced: people have told their devices to trust it.
func (o initOptions) publicCA() (*mtls.CA, string, error) {
	certPath, keyPath := filepath.Join(o.hostDir, fileCACert), filepath.Join(o.hostDir, fileCAKey)
	cert, err := existing(o.hostDir, fileCACert)
	if err != nil {
		return nil, "", err
	}
	key, err := existing(o.hostDir, fileCAKey)
	if err != nil {
		return nil, "", err
	}
	made := cert == "" && key == ""
	if made {
		cert, key = mtls.NewCA()
	} else if cert == "" || key == "" {
		return nil, "", fmt.Errorf("only one of %s and %s is there: put the other back from your backup, or delete both to get a new CA, which every device must then trust again", certPath, keyPath)
	}
	ca, err := mtls.ParseCA(cert, key)
	if err != nil {
		return nil, "", fmt.Errorf("%s and %s: %w; put them back from your backup, or delete both to get a new CA, which every device must then trust again", certPath, keyPath, err)
	}
	if !made {
		o.say("kept      %s", certPath)
		o.say("kept      %s", keyPath)
		return ca, cert, nil
	}
	// The key is for init alone, so unlike the other host files it is not readable by everybody.
	for _, f := range []struct {
		name, content string
		mode          os.FileMode
	}{{fileCAKey, key, 0o400}, {fileCACert, cert, 0o444}} {
		if err := o.writeAtomic(o.hostDir, f.name, strings.TrimSpace(f.content)+"\n", f.mode, true); err != nil {
			return nil, "", err
		}
		o.say("created   %s", filepath.Join(o.hostDir, f.name))
	}
	return ca, cert, nil
}

// issuePublic puts the certificates for browsers and for scales in the api directory, with the CA's
// certificate (not its key). A certificate stays until it no longer fits or half of its validity is
// over, so that running init often does not change fingerprints. The YOW certificate also covers
// every device host name given with --device-name, so that one HTTPS certificate can serve them all.
// The host directory gets a copy of each for a reverse proxy, made again when it is missing or differs.
func (o initOptions) issuePublic(ca *mtls.CA, caPEM string) error {
	if err := o.share(o.apiDir, fileCACert, strings.TrimSpace(caPEM)); err != nil {
		return err
	}
	yowWithDevices := append(append([]string{}, o.yowNames...), o.deviceHostNames()...)
	for _, c := range []struct {
		flag, cn, certFile, keyFile, proxy string
		names                              []string
	}{
		{"--web-name", "DexaFix web", fileWebTLSCert, fileWebTLSKey, dirProxyWeb, o.webNames},
		{"--yow-name", "DexaFix YOW", fileYowTLSCert, fileYowTLSKey, dirProxyYow, yowWithDevices},
		{"--wsm02-name", "DexaFix WSM02", fileWsm02TLSCert, fileWsm02TLSKey, dirProxyWsm02, o.wsm02Names},
	} {
		names, err := mtls.ServerNames(c.names)
		if err != nil {
			return fmt.Errorf("%s: %w", c.flag, err)
		}
		cert, err := existing(o.apiDir, c.certFile)
		if err != nil {
			return err
		}
		key, err := existing(o.apiDir, c.keyFile)
		if err != nil {
			return err
		}
		if ca.Current(cert, key, names, o.validity/2) {
			o.say("kept      %s", filepath.Join(o.apiDir, c.certFile))
		} else {
			cert, key = ca.IssueServer(names, c.cn, o.validity)
			for _, f := range [][2]string{{c.keyFile, key}, {c.certFile, cert}} {
				if err := o.put(o.apiDir, f[0], f[1]); err != nil {
					return err
				}
			}
		}
		for _, f := range [][2]string{{fileProxyKey, key}, {fileProxyCert, cert}} {
			if err := o.share(o.proxyDir(c.proxy), f[0], strings.TrimSpace(f[1])); err != nil {
				return err
			}
		}
	}
	return nil
}

// parseOwner reads "uid:gid" (or just "uid", which also sets the group); empty means "leave it".
func parseOwner(s string) (uid, gid int, err error) {
	if s == "" {
		return -1, -1, nil
	}
	u, g, _ := strings.Cut(s, ":")
	if g == "" {
		g = u
	}
	if uid, err = strconv.Atoi(u); err != nil || uid < 0 {
		return 0, 0, fmt.Errorf("--chown %q: use uid:gid, such as 568:568", s)
	}
	if gid, err = strconv.Atoi(g); err != nil || gid < 0 {
		return 0, 0, fmt.Errorf("--chown %q: use uid:gid, such as 568:568", s)
	}
	return uid, gid, nil
}

var secretsInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Create every secret and the mutual TLS certificates for the Compose deployment",
	Long: `Creates what deploy/docker-compose.yaml needs, in directories you name. Run it again at any time:
it never replaces a password, encryption key or shared secret that exists, and makes a new set of
mutual TLS certificates.

  --host-dir     passwords, connection strings and the two encryption keys. BACK THESE UP together with
                 the database: without an encryption key the encrypted values cannot be read again.
                 The files are created only when missing. Also ca_cert and ca_key, this deployment's own
                 CA, valid for 100 years: trust ca_cert on your devices once. ca_key stays in this
                 directory; keep it private and in the backup. With --api-dir, also proxy/web,
                 proxy/yow and proxy/wsm02: copies of the three certificates below with their keys
                 (fullchain.pem and privkey.pem), for a reverse proxy that ends TLS itself. Mount the
                 folder, not the files, and reload the proxy after init has run. With --api-dir also, for each device
                 that could verify this server, devices/<model> (ca.pem, ca.der, ca.pub.pem,
                 fullchain.pem, privkey.pem) and device_ca_keys: the small CAs of the models that cannot
                 use ca_cert. BACK THESE UP too. The api directory gets the certificates of the small CAs
                 (device_cas, never their keys) for Admin -> Overlays. By default the devices' server
                 certificates carry the YOW gateway's names (--yow-name), or --wsm02-name for the
                 Sleep mat models; --device-name MODEL=HOST gives one model its own host names instead
  --api-dir      the secrets of the api process, and the source of truth for the secrets it shares:
                 service_secret, worker_secret, body_secret, body_token_key (kept once), its
                 certificates (mtls_*, and body_mtls_* for the link to the body service), and
                 valkey_url (made from valkey_password in --host-dir, for the optional Valkey server).
                 Also ca_cert and the certificates that CA issues: web_tls_* for browsers (--web-name),
                 yow_tls_* for scales (--yow-name and every device host name of --device-name) and
                 wsm02_tls_* for the Withings Sleep mat (--wsm02-name). They are issued again when a
                 name or the CA changed, or half of their validity is over
  --web-dir      service_secret and the web process's client certificate
  --worker-dir   PROVIDER=DIR, once for each provider (withings=..., strengthlevel=..., oidc=..., mail=...): worker_secret
                 (that provider's own; the api directory holds worker_secret_<provider> for each) and
                 the same client certificate. Give each provider's workers a directory of their own, so
                 a compromised worker cannot read the secret of another provider. A plain
                 --worker-dir DIR (the older form) still works: one directory and one
                 worker_secret that opens every provider
  --yow-dir      yow_secret, the gateway's client certificate (role yow, from a CA of its own) and the CA
                 of the api process's certificate: all the YOW gateway (dexafix serve yow) needs. The api
                 directory gets yow_secret, yow_mtls_ca and mtls_client_ca (the CAs of the web and yow
                 links together, for --internal-tls-client-ca-file)
  --body-dir     body_secret, body_token_pub (the public half: it can check tokens, not make them)
                 and the body service's certificate
  --device-name  MODEL=HOST, once for each host name a reverse proxy serves a device model of yours
                 by, such as WBS13=wbs13.example.com (repeatable; a model may have several names).
                 That model's certificate in devices/<model>, including its rsa entry where it has
                 one, carries these names instead of the YOW gateway's; the pinned certificates keep
                 the name in the firmware. Every device host name also goes into yow_tls_cert
  --db-dir       db_admin_password, for the database container
  --dbsetup-dir  admin_dsn and the two role passwords, for dexafix db provision
  --valkey-dir   valkey_password, for the optional Valkey container

The api and body directories also get their connection string and encryption key (dsn and
encryption_key, body_dsn and body_encryption_key), so a container needs no file from the host.

Who runs it: the Compose file starts init as 568:568, like the other containers, with --chown 568:568.
Then the folders must already belong to that user (the host folder ./secrets: chown 568:568 and
chmod 700; the volumes are made that way by the image). If an owner or a mode would have to change
and init may not change it, it stops and tells you to run it as root once:

  docker compose run --rm --user 0:0 init

As root it gives the folders to --chown's owner, so later runs as 568:568 need nothing.

The mutual TLS certificates are replaced atomically and are valid for --mtls-days days (397 by default, so
run init at least once a year; the Compose file runs it at every start). The processes read changed
certificate files again within 30 seconds, so they need no restart.`,
	Example: `# on the host, for a deployment that is not Compose:
dexafix secrets init --host-dir ./secrets/host --api-dir ./secrets/api --web-dir ./secrets/web \
  --worker-dir withings=./secrets/worker-withings --worker-dir strengthlevel=./secrets/worker-strengthlevel \
  --worker-dir oidc=./secrets/worker-oidc --worker-dir mail=./secrets/worker-mail --body-dir ./secrets/body
# as the Compose init container: it starts by itself at every docker compose up`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		f := cmd.Flags()
		o := initOptions{log: cmd.ErrOrStderr()}
		o.hostDir, _ = f.GetString("host-dir")
		o.apiDir, _ = f.GetString("api-dir")
		o.webDir, _ = f.GetString("web-dir")
		dirs, _ := f.GetStringSlice("worker-dir")
		var err error
		if o.workerDirs, err = parseWorkerDirs(dirs); err != nil {
			return err
		}
		for _, e := range dirs {
			if !strings.Contains(e, "=") && e != "" {
				if o.legacyWorkerDir != "" {
					return errors.New("--worker-dir names a plain directory twice")
				}
				o.legacyWorkerDir = e
				log.Warn().Str("dir", e).Msg("--worker-dir without PROVIDER= makes one worker secret for every provider; use --worker-dir withings=DIR --worker-dir strengthlevel=DIR")
			}
		}
		o.bodyDir, _ = f.GetString("body-dir")
		o.yowDir, _ = f.GetString("yow-dir")
		o.dbDir, _ = f.GetString("db-dir")
		o.dbsetupDir, _ = f.GetString("dbsetup-dir")
		o.valkeyDir, _ = f.GetString("valkey-dir")
		o.dbHost, _ = f.GetString("db-host")
		o.valkeyHost, _ = f.GetString("valkey-host")
		o.apiNames, _ = f.GetStringSlice("api-name")
		o.bodyNames, _ = f.GetStringSlice("body-name")
		o.webNames, _ = f.GetStringSlice("web-name")
		o.yowNames, _ = f.GetStringSlice("yow-name")
		o.wsm02Names, _ = f.GetStringSlice("wsm02-name")
		deviceEntries, _ := f.GetStringSlice("device-name")
		if o.deviceNames, err = parseDeviceNames(deviceEntries); err != nil {
			return err
		}
		days, _ := f.GetInt("mtls-days")
		if days < 1 {
			return errors.New("--mtls-days must be at least 1")
		}
		o.validity = time.Duration(days) * 24 * time.Hour
		owner, _ := f.GetString("chown")
		if o.uid, o.gid, err = parseOwner(owner); err != nil {
			return err
		}
		return o.run()
	},
}

func init() {
	f := secretsInitCmd.Flags()
	f.String("host-dir", "", "directory for the passwords, connection strings and encryption keys to back up (created only when missing)")
	f.String("api-dir", "", "directory of the api process (the source of the secrets it shares)")
	f.String("web-dir", "", "directory of the web process")
	f.StringSlice("worker-dir", nil, "PROVIDER=DIR: directory of the workers of one provider (repeat for each provider)")
	f.String("body-dir", "", "directory of the body service")
	f.String("yow-dir", "", "directory of the YOW gateway")
	f.String("db-dir", "", "directory of the database container (db_admin_password)")
	f.String("dbsetup-dir", "", "directory of the db-setup container (admin_dsn and the two role passwords, for dexafix db provision)")
	f.String("valkey-dir", "", "directory of the Valkey container (valkey_password)")
	f.String("db-host", "db", "host name of the database in the connection strings")
	f.String("valkey-host", "valkey", "host name of the optional Valkey server in its URL")
	f.StringSlice("api-name", []string{"api"}, "host name the web process and workers reach the api process by (repeatable)")
	f.StringSlice("body-name", []string{"body"}, "host name the api process reaches the body service by (repeatable)")
	f.StringSlice("web-name", nil, "host name or IP address browsers open the pages by, for the web certificate (repeatable; localhost is always in it)")
	f.StringSlice("yow-name", nil, "host name or IP address scales and bridges reach the YOW gateway by, for its certificate (repeatable; localhost is always in it)")
	f.StringSlice("wsm02-name", nil, "host name or IP address the Withings Sleep mat reaches its reverse proxy by, for its certificate (repeatable; localhost is always in it)")
	f.StringSlice("device-name", nil, "MODEL=HOST: host name or IP address a reverse proxy serves one device model by, for that model's certificate, such as WBS13=wbs13.example.com (repeatable; also added to the YOW certificate)")
	f.Int("mtls-days", 397, "days the mutual TLS, web, YOW and WSM02 certificates are valid")
	f.String("chown", "", "give the directories and files to uid:gid, such as 568:568. As root init does it; as that user it has nothing to change; as anybody else it stops and tells you to run it as root once")
	secretsCmd.AddCommand(secretsInitCmd)
}

// parseWorkerDirs reads the PROVIDER=DIR entries of --worker-dir.
func parseWorkerDirs(entries []string) (map[string]string, error) {
	known := map[string]bool{}
	for _, n := range builtin.Names() {
		known[n] = true
	}
	out := map[string]string{}
	for _, e := range entries {
		name, dir, ok := strings.Cut(e, "=")
		if !ok && e != "" && !strings.Contains(e, "=") {
			continue // a plain directory: the legacy form, handled by the caller
		}
		if !ok || dir == "" || !known[name] {
			return nil, fmt.Errorf("--worker-dir %q: write PROVIDER=DIR with a provider of %s, such as withings=/secrets/worker-withings", e, strings.Join(builtin.Names(), ", "))
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("--worker-dir names %s twice", name)
		}
		out[name] = dir
	}
	return out, nil
}
