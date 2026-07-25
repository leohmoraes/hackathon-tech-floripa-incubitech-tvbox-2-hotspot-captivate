package main

import (
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agendamento/internal/config"
	"agendamento/internal/db"
	"agendamento/internal/handlers"
	"agendamento/internal/tlsutil"
)

func main() {
	cfg := config.Load()

	if err := os.MkdirAll(cfg.UploadsDir, 0o755); err != nil {
		log.Fatalf("uploads: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o755); err != nil {
		log.Fatalf("data: %v", err)
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("banco: %v", err)
	}
	defer database.Close()

	lanIP := detectLANIP()
	var extraIPs []net.IP
	if lanIP != "" {
		extraIPs = append(extraIPs, net.ParseIP(lanIP))
	}

	cert, err := tlsutil.EnsureCert(cfg.CertsDir, extraIPs)
	if err != nil {
		log.Fatalf("certificado TLS: %v", err)
	}

	srv, err := handlers.New(cfg, database)
	if err != nil {
		log.Fatalf("servidor: %v", err)
	}

	fmt.Println("========================================")
	fmt.Println("  Servidor de Agendamento (ARM / TV Box)")
	fmt.Println("========================================")
	fmt.Printf("  Pasta:  %s\n", cfg.BaseDir)
	fmt.Printf("  Painel: http://127.0.0.1:%s\n", cfg.Port)
	if lanIP != "" {
		fmt.Printf("  Painel: http://%s:%s\n", lanIP, cfg.Port)
		fmt.Printf("  Admin:  http://%s:%s/adm\n", lanIP, cfg.Port)
	}
	if cfg.PublicHTTPSURL != "" {
		fmt.Printf("  Form:   %s/formulario (PUBLIC_HTTPS_URL)\n", cfg.PublicHTTPSURL)
	} else if lanIP != "" {
		fmt.Printf("  Form:   https://%s:%s/formulario\n", lanIP, cfg.TLSPort)
	}
	fmt.Println("  (HTTPS no formulário — necessário para a câmera)")
	if cfg.ForceHTTPSForm {
		fmt.Println("  /formulario em HTTP redireciona para HTTPS")
	}
	fmt.Println("========================================")

	httpServer := &http.Server{
		Addr:              "0.0.0.0:" + cfg.Port,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	httpsServer := &http.Server{
		Addr:              "0.0.0.0:" + cfg.TLSPort,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		},
	}

	go func() {
		log.Printf("HTTPS (formulário/câmera) em :%s", cfg.TLSPort)
		if err := httpsServer.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
			log.Fatalf("https: %v", err)
		}
	}()

	log.Printf("HTTP (painel TV) em :%s", cfg.Port)
	log.Fatal(httpServer.ListenAndServe())
}

func detectLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(iface.Name)
		if strings.Contains(name, "docker") || strings.Contains(name, "veth") || strings.Contains(name, "br-") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4[0] == 169 {
				continue
			}
			if ip4.IsPrivate() {
				return ip4.String()
			}
			if fallback == "" {
				fallback = ip4.String()
			}
		}
	}
	return fallback
}
