package tcpee

import _ "embed"

// ExampleConfig is the bundled copy of example.conf, used by -e to scaffold
// configuration files when example.conf is not present in the working
// directory.
//
//go:embed example.conf
var ExampleConfig []byte
