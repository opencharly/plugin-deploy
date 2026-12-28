// Package deploy serves the command `charly deploy` (D-PLUG-1).
package deploy

import (
	"github.com/opencharly/plugin-deploy/command"
	"github.com/opencharly/sdk"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

type server struct{ *sdk.Meta }

// NewServer is the plugin's method-table server.
func NewServer() pb.CharlyServer {
	d := spec.DescribeOutput{Module: "github.com/opencharly/plugin-deploy"}
	d.Method.Subcommand = map[string][]spec.Word{"deploy": {"run"}}
	return server{sdk.NewMeta(d)}
}

// Run answers the `run` row of the command.
func (server) Run(stream pb.Charly_RunServer) error { return command.Serve(stream) }
