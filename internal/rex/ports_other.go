//go:build !linux

package rex

// listPorts finds none: the machines tabs run on over ssh run Linux.
func listPorts() []PortInfo { return nil }
