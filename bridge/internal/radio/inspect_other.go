//go:build (!linux || android) && (!darwin || ios || !cgo)

package radio

import "context"

// InspectLayout is not there on Windows: WinRT fails on the characteristics of some services.
func InspectLayout(context.Context, string) (LayoutReport, error) {
	return LayoutReport{}, ErrGATTUnsupported
}

const GATTInspectionAvailable = false
const GATTInspectionBackend = "unsupported backend"

func InspectGATT(context.Context, string, GATTProgress) (GATTReport, error) {
	return GATTReport{}, ErrGATTUnsupported
}

func InspectSleep(context.Context, string, bool) (SleepReport, error) {
	return SleepReport{}, ErrGATTUnsupported
}
