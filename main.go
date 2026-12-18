package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/app"
	"github.com/SIGTERM-015/TripleAAABatteries/internal/server"
	"github.com/SIGTERM-015/TripleAAABatteries/internal/steam"
)

func main() {
	noOpen := flag.Bool("no-open", false, "no abrir el navegador automáticamente")
	port := flag.Int("port", 0, "puerto TCP en 127.0.0.1 (0 = puerto libre)")
	showVersion := flag.Bool("version", false, "mostrar versión y salir")
	flag.Parse()

	if *showVersion || (flag.NArg() > 0 && flag.Arg(0) == "version") {
		fmt.Printf("TripleAAABatteries %s\n", app.AppVersion)
		return
	}

	application, err := app.New()
	if err != nil {
		log.Fatalf("error iniciando TripleAAABatteries: %v", err)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("no se pudo escuchar en %s: %v", addr, err)
	}

	url := fmt.Sprintf("http://%s", ln.Addr().String())
	fmt.Printf("TripleAAABatteries %s escuchando en %s\n", app.AppVersion, url)

	if !*noOpen {
		if err := steam.OpenURL(url); err != nil {
			log.Printf("aviso: no se pudo abrir el navegador: %v", err)
		}
	}

	srv := &http.Server{
		Handler:           server.NewHandler(application),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("error del servidor HTTP: %v", err)
		}
	case <-ctx.Done():
		fmt.Println("\nCerrando TripleAAABatteries...")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			log.Printf("error al cerrar el servidor: %v", err)
		}
	}
}
