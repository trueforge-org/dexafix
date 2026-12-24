package patch

import "errors"

// The smallest image there is: every fixed header field of the three containers lies below it.
const minSize = 0x100

// Inspect decides whether the image is a sound one for the recipe's model and what it is.
//
// yow:mirror bridge/src/yow_bridge/firmware/__init__.py#inspect
func (c Checker) Inspect(data []byte) (Report, error) {
	p, err := profileOf(c.Recipe.Model)
	if err != nil {
		return Report{}, err
	}
	h := digest(data)
	if c.Blocked[h] {
		return Report{}, errors.New("Known defective WS-30 image; use the current release")
	}
	if len(data) < minSize || len(data) > c.Recipe.MaxSize {
		return Report{}, errors.New("Image size outside model bounds")
	}
	rep := Report{Model: p.Name, Size: len(data), SHA256: h, Bootloader: c.Recipe.Bootloader}
	stock := false
	switch c.Recipe.Model {
	case "WBS13":
		rep.Version, err = c.inspectWBS13(data)
	case "WBS05S":
		rep.Version, err = c.inspectWBS05S(data)
	default:
		rep.Version, stock, err = c.inspectLegacy(data, h)
	}
	if err != nil {
		return Report{}, err
	}
	switch {
	case h == c.Recipe.OutputSHA256:
		rep.Class, rep.ReleaseStatus = KnownRelease, c.Recipe.Status()
	case h == c.Recipe.SourceSHA256 || stock:
		rep.Class = KnownStock
	default:
		rep.Class = Custom
	}
	return rep, nil
}
