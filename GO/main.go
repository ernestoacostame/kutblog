package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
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

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-bgCtx.Done():
				return
			case <-ticker.C:
				if app.blogCfg != nil && app.blogCfg.HasPlugin("fediverse-repost") {
					app.frRunDueQueue(5)
				}
			}
		}
	}()

	go func() {
		log.Printf("KutBlog (Go) escuchando en http://%s (data_dir=%s)", svcCfg.ListenAddr, svcCfg.DataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-stop
	bgCancel()
	log.Printf("Apagando KutBlog (Go) de forma segura...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("Error durante shutdown: %v", err)
	}
}
