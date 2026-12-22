package scalebackend

import (
	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/yow/scale/proto"
)

type (
	modelT = yowcommon.Model
	formT  = scaleproto.Form
)

var verifyLogin = scaleproto.VerifyLogin

func scaleRequest(path, query string) scaleapi.ScaleCallRequest {
	return scaleapi.ScaleCallRequest{Path: path, Query: query, ClientAddr: "203.0.113.9"}
}
