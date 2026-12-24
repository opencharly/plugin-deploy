// Command serve runs the plugin as a process of its own, on the descriptors core hands it (D-PROTO-2).
package main

import (
	deploy "github.com/opencharly/plugin-deploy"
	"github.com/opencharly/spec/transport"
)

func main() { transport.Serve(deploy.NewServer()) }
