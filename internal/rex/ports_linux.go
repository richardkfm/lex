package rex

import (
	"os"
	"slices"
	"strconv"
	"strings"
)

// localAddrs are the addresses a program listens on that localhost
// reaches, as /proc/net/tcp and tcp6 write them on the little-endian
// machines Lex runs on: any, 127.0.0.1, ::1, and 127.0.0.1 in IPv6, as
// Java's.
var localAddrs = []string{
	"00000000", "0100007F",
	"00000000000000000000000000000000", "00000000000000000000000001000000",
	"0000000000000000FFFF00000100007F",
}

// listener is a listening socket of /proc/net/tcp.
type listener struct {
	port  int
	uid   int
	inode string
}

// parseListeners reads the listening sockets localhost reaches.
func parseListeners(table string) (ls []listener) {
	for line := range strings.Lines(table) {
		// sl local_address rem_address st queues timer retrnsmt uid timeout inode …
		f := strings.Fields(line)
		if len(f) < 10 || f[3] != "0A" {
			continue
		}
		addr, hex, _ := strings.Cut(f[1], ":")
		port, err := strconv.ParseUint(hex, 16, 16)
		uid, uerr := strconv.Atoi(f[7])
		if err != nil || uerr != nil || port == 0 || !slices.Contains(localAddrs, addr) {
			continue
		}
		ls = append(ls, listener{int(port), uid, f[9]})
	}
	return ls
}

// listPorts returns the ports programs of this machine listen on: the
// user's, and those of others that are not the system's (from 1024), as
// the ones Docker publishes.
func listPorts() []PortInfo {
	var ls []listener
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		if b, err := os.ReadFile(f); err == nil {
			ls = append(ls, parseListeners(string(b))...)
		}
	}
	uid := os.Getuid()
	ports := map[int]PortInfo{}
	inodes := map[string]int{} // of the user's sockets, to their ports
	for _, l := range ls {
		if l.uid != uid && l.port < 1024 {
			continue
		}
		ports[l.port] = PortInfo{Port: l.port}
		if l.uid == uid {
			inodes[l.inode] = l.port
		}
	}
	for port, pid := range socketOwners(inodes) {
		p := inspect(pid)
		ports[port] = PortInfo{Port: port, Program: p.programName(), Dir: p.dir}
	}
	all := make([]PortInfo, 0, len(ports))
	for _, p := range ports {
		// In order, by hand: they are few, and the generic sorts are 12 KB
		// of lex-server.
		i := len(all)
		all = append(all, p)
		for ; i > 0 && all[i-1].Port > p.Port; i-- {
			all[i] = all[i-1]
		}
		all[i] = p
	}
	return all
}

// socketOwners finds the processes that hold the sockets of inodes, by
// port: of several, as a server's workers, the first.
func socketOwners(inodes map[string]int) map[int]int {
	owners := map[int]int{}
	if len(inodes) == 0 {
		return owners
	}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := "/proc/" + e.Name() + "/fd"
		fds, _ := os.ReadDir(dir) // none of another user's
		for _, fd := range fds {
			to, _ := os.Readlink(dir + "/" + fd.Name())
			inode, ok := strings.CutPrefix(to, "socket:[")
			if !ok {
				continue
			}
			if port, ok := inodes[strings.TrimSuffix(inode, "]")]; ok && (owners[port] == 0 || pid < owners[port]) {
				owners[port] = pid
			}
		}
	}
	return owners
}
