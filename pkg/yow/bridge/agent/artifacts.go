package bridgeagent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
)

// Artifact describes a firmware image held by the bridge.
type Artifact struct {
	Model          string  `json:"model"`
	Version        uint32  `json:"version"`
	Size           int     `json:"size"`
	SHA256         string  `json:"sha256"`
	Bootloader     uint32  `json:"bootloader"`
	Classification string  `json:"classification"`
	ReleaseID      *string `json:"releaseId"`
	// ReleaseStatus is null or a string, and left out for a WBS13, as YOW does.
	ReleaseStatus json.RawMessage `json:"releaseStatus,omitempty"`
	ArtifactID    string          `json:"artifactId,omitempty"`
	Filename      string          `json:"filename,omitempty"`
	Compatible    bool            `json:"compatible"`
}

type stored struct {
	data []byte
	meta Artifact
}

type upload struct {
	id, model, sha, filename string
	size                     int
	data                     []byte
}

const (
	minImage, maxImage = 100, 2 << 20
	chunkSize          = 32 << 10
)

var (
	errDeclaration  = errors.New("Invalid firmware upload declaration")
	errOffset       = errors.New("Upload offset or transfer ID mismatch")
	errBase64       = errors.New("Only base64 data is allowed")
	errPadding      = errors.New("Incorrect padding")
	errBounds       = errors.New("Upload chunk exceeds declared bounds")
	errUpload       = errors.New("Unknown upload")
	errMismatch     = errors.New("Firmware upload length/hash mismatch")
	errReadOffset   = errors.New("Invalid firmware download offset")
	errConfirmation = errors.New("Firmware confirmation does not match this device and image")
)

var (
	shaPattern    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	base64Pattern = regexp.MustCompile(`^[A-Za-z0-9+/]*={0,2}$`)
)

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // cannot fail
	return hex.EncodeToString(b)
}

// describe checks an image and says what it is, as YOW's inspect does.
func (a *Agent) describe(data []byte, model string) (Artifact, error) {
	report, err := a.cfg.Inspect(data, model)
	if err != nil {
		return Artifact{}, err
	}
	out := Artifact{Model: model, Version: report.Version, Size: report.Size, SHA256: report.SHA256,
		Bootloader: report.Bootloader, Classification: string(report.Class)}
	var status *string
	if report.Class == patch.KnownRelease {
		id := fmt.Sprintf("%s-%d", model, report.Version)
		out.ReleaseID, status = &id, &report.ReleaseStatus
	}
	if model != "WBS13" {
		out.ReleaseStatus = raw(status)
	}
	return out, nil
}

// baseName is the last part of a path, as Python's Path(name).name.
func baseName(name string) string {
	last := ""
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part != "" && part != "." {
			last = part
		}
	}
	return last
}

// keep stores an image and returns its description.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.artifact
func (a *Agent) keep(data []byte, model, filename string) (Artifact, error) {
	meta, err := a.describe(data, model)
	if err != nil {
		return Artifact{}, err
	}
	meta.ArtifactID, meta.Filename = newID(), baseName(filename)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.connected && a.session != nil && a.session.Model() == model {
		caps, err := a.session.Capabilities()
		meta.Compatible = err == nil && caps.OTA
	}
	if a.connected && a.mat != nil && model == bridgeproto.SleepModel {
		id, err := a.mat.Identity()
		meta.Compatible = err == nil && id.Capabilities.OTA
	}
	// A few images at most; firmware is never written to disk here.
	if len(a.artifacts) >= maxArtifacts {
		a.artifacts = a.artifacts[1:]
	}
	a.artifacts = append(a.artifacts, stored{data, meta})
	return meta, nil
}

func (a *Agent) begin(c command) (any, error) {
	size, ok := c.integer("size", -1)
	model, _ := text(c.params["model"])
	sha, _ := text(c.params["sha256"])
	if !ok || size < minImage || size > maxImage || !slices.Contains(scale.Models(), model) || !shaPattern.MatchString(sha) {
		return nil, errDeclaration
	}
	filename := "firmware.bin"
	if v, ok := text(c.params["filename"]); ok {
		filename = v
	}
	if r := []rune(filename); len(r) > 160 {
		filename = string(r[:160])
	}
	return a.startUpload(model, sha, filename, int(size))
}

// startUpload begins the transfer of an image to the bridge; there is one at a time.
func (a *Agent) startUpload(model, sha, filename string, size int) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upload = &upload{id: newID(), model: model, sha: sha, filename: filename, size: size}
	return map[string]any{"transferId": a.upload.id, "nextOffset": 0}, nil
}

func (a *Agent) chunk(c command) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.upload
	id, _ := text(c.params["transferId"])
	offset, ok := c.integer("offset", -1)
	if u == nil || id != u.id || !ok || offset != int64(len(u.data)) {
		return nil, errOffset
	}
	encoded, err := c.param("dataBase64")
	if err != nil {
		return nil, err
	}
	if !base64Pattern.MatchString(encoded) {
		return nil, errBase64
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errPadding
	}
	if len(data) < 1 || len(data) > chunkSize || len(data)+len(u.data) > u.size {
		return nil, errBounds
	}
	u.data = append(u.data, data...)
	return map[string]int{"nextOffset": len(u.data)}, nil
}

func (a *Agent) finish(c command) (any, error) {
	a.mu.Lock()
	u := a.upload
	if id, _ := text(c.params["transferId"]); u == nil || id != u.id {
		a.mu.Unlock()
		return nil, errUpload
	}
	a.upload = nil
	a.mu.Unlock()
	if sum := sha256.Sum256(u.data); len(u.data) != u.size || hex.EncodeToString(sum[:]) != u.sha {
		return nil, errMismatch
	}
	return a.keep(u.data, u.model, u.filename)
}

func (a *Agent) discard(c command) (any, error) {
	id, _ := text(c.params["artifactId"])
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upload = nil
	a.artifacts = slices.DeleteFunc(a.artifacts, func(x stored) bool { return x.meta.ArtifactID == id })
	return map[string]bool{"discarded": true}, nil
}

// useArtifact is firmware.inspect, artifact.read and firmware.install.
func (a *Agent) useArtifact(ctx context.Context, c command) (any, error) {
	id, err := c.param("artifactId")
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	i := slices.IndexFunc(a.artifacts, func(x stored) bool { return x.meta.ArtifactID == id })
	if i < 0 {
		a.mu.Unlock()
		return nil, fmt.Errorf("'%s'", id) // Python's KeyError
	}
	image, session, device := a.artifacts[i], a.session, a.deviceID
	a.mu.Unlock()
	if image.meta.Model == bridgeproto.SleepModel && c.name != bridgeproto.CmdArtifactRead {
		return nil, errIsMat
	}
	if c.name == bridgeproto.CmdArtifactRead {
		offset, ok := c.integer("offset", 0)
		if !ok || offset < 0 || offset > int64(len(image.data)) {
			return nil, errReadOffset
		}
		end := min(int(offset)+chunkSize, len(image.data))
		return map[string]any{"dataBase64": base64.StdEncoding.EncodeToString(image.data[offset:end]),
			"nextOffset": end, "done": end == len(image.data)}, nil
	}
	inspected, err := a.describe(image.data, image.meta.Model)
	if err != nil {
		return nil, err
	}
	if c.name == bridgeproto.CmdFirmwareInspect {
		inspected.ArtifactID, inspected.Filename = image.meta.ArtifactID, image.meta.Filename
		inspected.Compatible = image.meta.Compatible
		return inspected, nil
	}
	// The consent follows from the bytes inspected now, not from the server or the description:
	// a sound container is not a known release.
	confirmation := bridgeproto.FlashUnknown
	if inspected.Classification == string(patch.KnownRelease) || inspected.Classification == string(patch.KnownStock) {
		confirmation = bridgeproto.Flash
	}
	if sha, _ := text(c.params["sha256"]); sha != inspected.SHA256 || session.Model() != image.meta.Model {
		return nil, errConfirmation
	}
	if got, _ := text(c.params["confirmation"]); got != confirmation {
		return nil, fmt.Errorf("Type %s to confirm this firmware image", confirmation)
	}
	release, err := a.prepareTransfer(c, inspected.SHA256, image.meta.Model, device)
	if err != nil {
		return nil, err
	}
	defer release()
	return session.Install(ctx, image.data, func(stage string, done, total int) { a.progress(c, stage, done, total) })
}

// prepareTransfer journals a transfer that is about to start and keeps the computer awake; release
// ends that.
func (a *Agent) prepareTransfer(c command, sha, model string, device *string) (release func(), err error) {
	err = a.journal(map[string]any{"operationId": c.operationID, "state": "prepared", "sha256": sha,
		"model": model, "deviceId": device, "at": stamp(a.cfg.Now())})
	if err != nil {
		return nil, err
	}
	if a.cfg.KeepAwake != nil {
		release, err = a.cfg.KeepAwake()
		if err == nil {
			return release, nil
		}
		a.cfg.Logf("Could not keep the computer awake during the update, so keep it awake yourself: %v", err)
	}
	return func() {}, nil
}
