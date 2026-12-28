//go:build (!linux || android) && (!darwin || ios || !cgo)

package radio

import "context"

const GATTInspectionAvailable = false
const GATTInspectionBackend = "unsupported backend"

func InspectGATT(context.Context, string, GATTProgress) (GATTReport, error) {
	return GATTReport{}, ErrGATTUnsupported
}
