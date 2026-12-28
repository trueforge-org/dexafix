package radio

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

// LayoutReport is the GATT table of one device: UUIDs and properties, never a value or an identifier.
type LayoutReport struct {
	Services  []LayoutService `json:"services"`
	Truncated bool            `json:"truncated,omitempty"`
}

type LayoutService struct {
	UUID            string                 `json:"uuid"`
	Characteristics []LayoutCharacteristic `json:"characteristics"`
	// Incomplete: the system refused to list the characteristics of this service.
	Incomplete bool `json:"incomplete,omitempty"`
}

type LayoutCharacteristic struct {
	UUID       string   `json:"uuid"`
	Properties []string `json:"properties"`
}

const (
	layoutCloseLimit         = 3 * time.Second
	maxLayoutServices        = 64
	maxLayoutCharacteristics = 256 // of all services together
)

var (
	shortUUID    = regexp.MustCompile(`^([0-9a-f]{4}|[0-9a-f]{8})$`)
	longUUID     = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	propertyName = regexp.MustCompile(`^[a-z][a-z-]{0,39}$`)
)

// layoutUUID is the full lower-case form; CoreBluetooth shortens the UUIDs of the Bluetooth SIG.
func layoutUUID(s string) (string, bool) {
	s = strings.ToLower(s)
	if shortUUID.MatchString(s) {
		return strings.Repeat("0", 8-len(s)) + s + "-0000-1000-8000-00805f9b34fb", true
	}
	return s, longUUID.MatchString(s)
}

// layoutBuilder keeps the limits of a report. What is not a UUID or a property name is left out.
type layoutBuilder struct {
	report LayoutReport
	count  int
}

func (b *layoutBuilder) service(uuid string) bool {
	uuid, ok := layoutUUID(uuid)
	if !ok {
		return false
	}
	if len(b.report.Services) == maxLayoutServices {
		b.report.Truncated = true
		return false
	}
	b.report.Services = append(b.report.Services, LayoutService{UUID: uuid, Characteristics: []LayoutCharacteristic{}})
	return true
}

// characteristic adds to the last service.
func (b *layoutBuilder) characteristic(uuid string, properties []string) {
	uuid, ok := layoutUUID(uuid)
	if !ok {
		return
	}
	if b.count == maxLayoutCharacteristics {
		b.report.Truncated = true
		return
	}
	b.count++
	c := LayoutCharacteristic{UUID: uuid, Properties: []string{}}
	for _, p := range properties {
		if propertyName.MatchString(p) && len(c.Properties) < 16 {
			c.Properties = append(c.Properties, p)
		}
	}
	s := &b.report.Services[len(b.report.Services)-1]
	s.Characteristics = append(s.Characteristics, c)
}

func (b *layoutBuilder) done() LayoutReport {
	if b.report.Services == nil {
		b.report.Services = []LayoutService{}
	}
	return b.report
}

// parseLayout reads the listing of inspect_darwin.m, one record a line: "S <uuid>" is a service,
// "C <uuid> <property>..." a characteristic of it and "E" says that listing them failed.
func parseLayout(listing string) LayoutReport {
	var b layoutBuilder
	open := false
	for line := range strings.Lines(listing) {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 2 && fields[0] == "S":
			open = b.service(fields[1])
		case open && len(fields) >= 2 && fields[0] == "C":
			b.characteristic(fields[1], fields[2:])
		case open && len(fields) == 1 && fields[0] == "E":
			b.report.Services[len(b.report.Services)-1].Incomplete = true
		}
	}
	return b.done()
}

// layoutTransport is one connection of CoreBluetooth.
type layoutTransport interface {
	open(context.Context) error
	layout(context.Context) (string, error)
	close(context.Context) error
}

// listLayout always closes, also when opening failed: the request may still be pending.
func listLayout(ctx context.Context, t layoutTransport) (LayoutReport, error) {
	return withLayout(ctx, t, func(r LayoutReport) (LayoutReport, error) { return r, nil })
}

// Keep the same native connection from discovery through the optional reads.
func withLayout[T any](ctx context.Context, t layoutTransport, visit func(LayoutReport) (T, error)) (report T, err error) {
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), layoutCloseLimit)
		defer stop()
		if closeErr := t.close(cleanup); err == nil && closeErr != nil {
			err = errors.New("Bluetooth disconnect failed")
		}
	}()
	if err := t.open(ctx); err != nil {
		return report, err
	}
	listing, err := t.layout(ctx)
	if err != nil {
		return report, err
	}
	return visit(parseLayout(listing))
}
