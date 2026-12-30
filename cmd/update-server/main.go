package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"

	"azursql/internal/config"
	"azursql/internal/updater"
)

func main() {
	addr := flag.String("addr", "0.0.0.0:17890", "Listen address for local update channel")
	dir := flag.String("dir", "./AzurSQL-win64-portable", "Portable build directory containing AzurSQL.exe and plugins/")
	version := flag.String("version", config.AppVersion, "Reported version string")
	flag.Parse()

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		log.Fatalf("resolve directory: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		m, err := updater.BuildManifest(absDir, *version)
		if err != nil {
			http.Error(w, "Build not ready: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, "AzurSQL Local Update Channel\n")
		fmt.Fprintf(w, "Directory : %s\n", absDir)
		fmt.Fprintf(w, "Version   : %s\n", m.Version)
		fmt.Fprintf(w, "SHA-256   : %s\n", m.ExeSHA256)
		fmt.Fprintf(w, "Size      : %.2f MB (%d bytes)\n", float64(m.ExeSize)/(1024*1024), m.ExeSize)
		fmt.Fprintf(w, "Built At  : %s\n", m.BuiltAt)
		fmt.Fprintf(w, "Plugins   : %d file(s)\n\n", len(m.PluginFiles))
		fmt.Fprintf(w, "Endpoints:\n")
		fmt.Fprintf(w, "  GET /manifest.json\n")
		fmt.Fprintf(w, "  GET /download/%s\n", updater.ExeFileName)
		fmt.Fprintf(w, "  GET /download/plugins.zip\n")
	})

	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		m, err := updater.BuildManifest(absDir, *version)
		if err != nil {
			log.Printf("[UPDATE-SRV] manifest error: %v", err)
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(m)
	})

	mux.HandleFunc("/download/"+updater.ExeFileName, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		exePath := filepath.Join(absDir, updater.ExeFileName)
		log.Printf("[UPDATE-SRV] serving %s to %s", exePath, r.RemoteAddr)
		http.ServeFile(w, r, exePath)
	})

	mux.HandleFunc("/download/plugins.zip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="plugins.zip"`)
		pluginsDir := filepath.Join(absDir, "plugins")
		log.Printf("[UPDATE-SRV] streaming plugins.zip from %s to %s", pluginsDir, r.RemoteAddr)
		if _, err := updater.BuildPluginsZip(pluginsDir, w); err != nil {
			log.Printf("[UPDATE-SRV] plugins.zip error: %v", err)
		}
	})

	ln, err := net.Listen("tcp4", *addr)
	if err != nil {
		log.Fatalf("listen tcp4 %s: %v", *addr, err)
	}
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		port = "17890"
	}

	log.Printf("AzurSQL Local Update Channel listening on %s (tcp4)", ln.Addr().String())
	log.Printf("  Windows localhost URL: http://127.0.0.1:%s", port)
	if addrs, aErr := net.InterfaceAddrs(); aErr == nil {
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
				if ip4 := ipNet.IP.To4(); ip4 != nil {
					log.Printf("  WSL IP fallback URL  : http://%s:%s", ip4.String(), port)
				}
			}
		}
	}
	log.Printf("  Serving directory    : %s", absDir)
	log.Printf("  (Rebuild anytime with `make package-win`; no server restart needed.)")
	if err := http.Serve(ln, mux); err != nil {
		log.Fatalf("update server stopped: %v", err)
	}
}
