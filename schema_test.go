package deploy

import (
	"testing"

	"github.com/opencharly/sdk/plugintest"
)

func TestTheSchemaTakesTheArgumentsAndNothingElse(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{"#DeploySubcommand": {
		`{"args":["add","web","box"]}`: true,
		`{"args":[]}`:                  true,
		`{}`:                           false,
		`{"args":"add"}`:               false,
		`{"args":["add"],"a":1}`:       false,
	}})
}
