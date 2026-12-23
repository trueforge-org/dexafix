package scalebackend

import (
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

type (
	modelT = devicemodel.Model
	formT  = scaleproto.Form
)

var verifyLogin = scaleproto.VerifyLogin

func scaleRequest(path, query string) scaleapi.ScaleCallRequest {
	return scaleapi.ScaleCallRequest{Path: path, Query: query, ClientAddr: "203.0.113.9"}
}
