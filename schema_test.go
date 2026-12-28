package deploy

import (
	"testing"

	"github.com/opencharly/sdk/plugintest"
)

func TestTheSchemaTakesTheArgumentsAndNothingElse(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{
		"#DeploySubcommand.add.argument": {
			`{"name":"web"}`: true,
			`{"name":"web","box":"web-box","kind":"vm"}`:             true,
			`{"name":"web","connect":"shell","require":["a.shell"]}`: true,
			`{"box":"web-box"}`:             false,
			`{"name":"Web"}`:                false,
			`{"name":"web","kind":"local"}`: false,
			`{"name":"web","unknown":1}`:    false,
		},
		"#DeploySubcommand.del.argument": {
			`{"name":"web"}`:           true,
			`{"name":"web","box":"x"}`: false,
			`{}`:                       false,
		},
	})
}
