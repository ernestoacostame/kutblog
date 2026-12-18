package main

import (
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	cfgPath := flag.String("config", "config.json", "Ruta al archivo config.json del servicio")
	flag.Parse()

	svcCfg, err := loadServiceConfig(*cfgPath)
	if err != nil {
		log.Printf("Aviso leyendo %s (%v), usando valores por defecto", *cfgPath, err)
	}

	app := NewApp(svcCfg)
	srv := &http.Server{
		Addr:              svcCfg.ListenAddr,
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("KutBlog (Go) escuchando en http://%s (data_dir=%s)", svcCfg.ListenAddr, svcCfg.DataDir)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
