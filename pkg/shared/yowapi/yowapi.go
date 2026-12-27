// Package yowapi holds what the api process and the YOW gateway (serve yow) agree on first: where the
// gateway's door is and the header that carries its secret. The routes behind the door are added with
// the gateway itself.
package yowapi

// Prefix is the path of the gateway's endpoints on the api's internal listener. Only yow_secret opens
// them, and yow_secret opens nothing else.
const Prefix = "/internal/v1/yow"

// HeaderYow carries the yow secret.
const HeaderYow = "X-Dexafix-Yow"
