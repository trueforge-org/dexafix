// Package power keeps the computer from sleeping or shutting down while the bridge transfers a
// firmware image: a scale whose transfer is cut off can be left unusable. It only asks; closing a
// lid, the power button or a forced shutdown may still win.
package power

// reason is what the system shows about the request.
const reason = "A scale's firmware is being updated"
