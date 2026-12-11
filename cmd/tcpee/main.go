package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"codeberg.org/gruf/go-config"
	"codeberg.org/gruf/go-logger/v2/log"
	"codeberg.org/gruf/tcpee"
)

// Defaults matching example.conf, used by the temporary (-t) mode.
const (
	defaultServerTimeout   = 300 * time.Second
	defaultClientTimeout   = 300 * time.Second
	defaultServerKeepAlive = 150 * time.Second
	defaultClientKeepAlive = 150 * time.Second
)

// usage prints usage string and exits with code.
func usage(code int) {
	fmt.Printf(`Usage: %s [$file]
       %s -c|--config $file
       %s -e $name
       %s -t $port,$dst [-t $port,$dst ...] [options]

Generate a config from example.conf:
  -e $name    create $name.conf from example.conf in the current directory
              (example.conf is written first if missing), then exit

Run temporary proxies without a config file (may be repeated):
  -t 4456,192.168.2.5:5432   listen on 0.0.0.0:4456, forward to the destination
  -t 127.0.0.1:4456,$dst      explicit listen address

Temporary mode options (defaults from example.conf):
  -server-timeout   300s
  -client-timeout   300s
  -server-keepalive 150s
  -client-keepalive 150s
  -proxy-proto      false
`, os.Args[0], os.Args[0], os.Args[0], os.Args[0])
	os.Exit(code)
}

// closeAll will block until all proxies have closed.
func closeAll(proxies []*tcpee.TCPProxy) {
	wg := sync.WaitGroup{}
	for _, proxy := range proxies {
		wg.Add(1)
		go func(p *tcpee.TCPProxy) {
			p.Close()
			wg.Done()
		}(proxy)
	}
	wg.Wait()
}

// multiFlag collects repeated flag values.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }

func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

// generateConfig copies example.conf to $name.conf, creating example.conf in
// the current directory from the bundled copy if it does not exist yet.
func generateConfig(name string) {
	example := "example.conf"
	if _, err := os.Stat(example); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(example, tcpee.ExampleConfig, 0644); err != nil {
			log.Fatalf("Failed writing %s: %v", example, err)
		}
		log.Printf("Created %s", example)
	} else if err != nil {
		log.Fatalf("Failed checking %s: %v", example, err)
	}

	data, err := os.ReadFile(example)
	if err != nil {
		log.Fatalf("Failed reading %s: %v", example, err)
	}

	target := name
	if !strings.HasSuffix(target, ".conf") {
		target += ".conf"
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, fs.ErrExist) {
		log.Fatalf("%s already exists", target)
	} else if err != nil {
		log.Fatalf("Failed creating %s: %v", target, err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(target)
		log.Fatalf("Failed writing %s: %v", target, err)
	}
	if err := f.Close(); err != nil {
		os.Remove(target)
		log.Fatalf("Failed writing %s: %v", target, err)
	}
	log.Printf("Generated %s from %s", target, example)
}

// tempSpec parses a "-t $port,$dst" specification into a src and dst address.
func tempSpec(spec string) (string, string, error) {
	src, dst, ok := strings.Cut(spec, ",")
	if !ok {
		return "", "", fmt.Errorf("expect {port},{dst}: %q", spec)
	}
	if !strings.Contains(src, ":") {
		src = "0.0.0.0:" + src
	}
	if err := checkHostPort(src); err != nil {
		return "", "", fmt.Errorf("bad listen address in %q: %w", spec, err)
	}
	if err := checkHostPort(dst); err != nil {
		return "", "", fmt.Errorf("bad destination address in %q: %w", spec, err)
	}
	return src, dst, nil
}

// checkHostPort validates an address as host:port with a numeric port.
func checkHostPort(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("bad port %q", port)
	}
	return nil
}

// run starts proxy blocks and blocks until a signal is received.
func run(proxies []*tcpee.TCPProxy) {
	var running []*tcpee.TCPProxy
	for _, proxy := range proxies {
		log.Printf("Starting proxy \"%s\"", proxy.Name)
		running = append(running, proxy)
	}

	// Wait on OS signals
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	sig := <-signals

	log.Printf("Signal %v received, closing proxies...", sig)
	go func() {
		// Close all + exit
		closeAll(running)
		os.Exit(0)
	}()

	// Give time to finish
	sleep := 30 * time.Second
	time.Sleep(sleep)
	log.Fatal("Proxies still running after %v, forcibly closing", sleep)
}

// runTemp starts temporary proxies described by -t specifications.
func runTemp(specs []string, proxy *tcpee.TCPProxy) {
	// Temporary proxies share one block: use its configuration for the block
	// itself and forward each specification through Proxy.
	proxy.Name = "tmp"

	for _, spec := range specs {
		src, dst, err := tempSpec(spec)
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			err := proxy.Proxy(src, dst)
			if err != nil && !errors.Is(err, tcpee.ErrProxyClosed) {
				closeAll([]*tcpee.TCPProxy{proxy})
				log.Fatal(err)
			}
		}()
	}

	run([]*tcpee.TCPProxy{proxy})
}

// runConfig starts proxy blocks read from the supplied configuration file.
func runConfig(configFile string) {
	// Read config from file
	tree := make(config.Tree)
	proxies := tree.Wildcard("*", map[string]interface{}{
		"server-timeout":   "",
		"client-timeout":   "",
		"server-keepalive": "",
		"client-keepalive": "",
		"proxy":            []interface{}{},
		"transparent":      false,
		"proxy-proto":      false,
	}, false, true)
	tree.Parse(configFile)
	tree = nil // to the GC with you!

	var blocks []*tcpee.TCPProxy
	for name, details := range *proxies {
		// Define used values
		var sTimeout, cTimeout time.Duration
		var sKeepAlive, cKeepAlive time.Duration
		var proxyProto bool
		var str string
		var err error

		// Parse provided details
		str, _ = details["server-timeout"].(string)
		sTimeout, err = time.ParseDuration(str)
		if err != nil {
			log.Fatalf("Failed parsing server-timeout: %v", err)
		}
		str, _ = details["client-timeout"].(string)
		cTimeout, err = time.ParseDuration(str)
		if err != nil {
			log.Fatalf("Failed parsing client-timeout: %v", err)
		}
		str, _ = details["server-keepalive"].(string)
		sKeepAlive, err = time.ParseDuration(str)
		if err != nil {
			log.Fatalf("Failed parsing server-keepalive: %v", err)
		}
		str, _ = details["client-keepalive"].(string)
		cKeepAlive, err = time.ParseDuration(str)
		if err != nil {
			log.Fatalf("Failed parsing client-keepalive: %v", err)
		}
		proxyProto, _ = details["proxy-proto"].(bool)

		// Create new proxy server
		proxy := &tcpee.TCPProxy{
			Name:            name,
			ProxyProto:      proxyProto,
			ClientKeepAlive: cKeepAlive,
			ServerKeepAlive: sKeepAlive,
			ClientTimeout:   cTimeout,
			ServerTimeout:   sTimeout,
		}

		// Iter supplied proxying addresses
		for _, entry := range details["proxy"].([]interface{}) {
			entry, _ := entry.(string)

			// Separate src + dst addresses
			split := strings.Split(entry, " -> ")
			if len(split) != 2 {
				log.Fatal(`Bad proxy configuration, expect "{src} -> {dst}"`)
			}

			// Start proxying!
			go func() {
				err := proxy.Proxy(split[0], split[1])
				if err != nil && !errors.Is(err, tcpee.ErrProxyClosed) {
					closeAll(blocks)
					log.Fatal(err)
				}
			}()
		}

		// Add to running proxies
		blocks = append(blocks, proxy)
	}

	run(blocks)
}

func main() {
	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	fs.Usage = func() { usage(1) }

	var configFile, exampleName string
	var temp multiFlag
	fs.StringVar(&configFile, "c", "", "configuration file")
	fs.StringVar(&configFile, "config", "", "configuration file")
	fs.StringVar(&exampleName, "e", "", "generate $name.conf from example.conf")
	fs.Var(&temp, "t", "temporary proxy: $port,$dst (repeatable)")

	// Temporary mode settings, defaults mirror example.conf.
	sTimeout := fs.Duration("server-timeout", defaultServerTimeout, "server timeout")
	cTimeout := fs.Duration("client-timeout", defaultClientTimeout, "client timeout")
	sKeepAlive := fs.Duration("server-keepalive", defaultServerKeepAlive, "server keepalive")
	cKeepAlive := fs.Duration("client-keepalive", defaultClientKeepAlive, "client keepalive")
	proxyProto := fs.Bool("proxy-proto", false, "write proxy protocol v1 headers")

	if err := fs.Parse(os.Args[1:]); err != nil {
		usage(1)
	}

	set := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	settingsUsed := false
	for _, name := range []string{
		"server-timeout", "client-timeout",
		"server-keepalive", "client-keepalive",
		"proxy-proto",
	} {
		if set[name] {
			settingsUsed = true
		}
	}

	args := fs.Args()
	switch {
	case set["e"] && exampleName == "":
		usage(1)

	case exampleName != "":
		if len(temp) > 0 || configFile != "" || len(args) > 0 || settingsUsed {
			usage(1)
		}
		generateConfig(exampleName)
		return

	case len(temp) > 0:
		if configFile != "" || len(args) > 0 {
			usage(1)
		}
		runTemp(temp, &tcpee.TCPProxy{
			ProxyProto:      *proxyProto,
			ClientKeepAlive: *cKeepAlive,
			ServerKeepAlive: *sKeepAlive,
			ClientTimeout:   *cTimeout,
			ServerTimeout:   *sTimeout,
		})

	case settingsUsed:
		log.Fatal("Temporary mode options require -t")

	default:
		if len(args) > 1 {
			usage(1)
		}
		if configFile != "" && len(args) == 1 {
			usage(1)
		}
		if configFile == "" {
			switch len(args) {
			case 1:
				configFile = args[0]
			case 0:
				configFile = "/etc/tcpee.conf"
			}
		}
		runConfig(configFile)
	}
}
