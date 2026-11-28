package main

import (
	"log"
	"net/http"
	"time"

	zako "github.com/natori-hrj/zako/go"
)

func main() {
	log.Fatal(newServer().ListenAndServe())
}

func newServer() *http.Server {
	app := zako.New()

	app.Get("/hello", func(r *zako.Request) zako.Response {
		return zako.Text("hello, zako!")
	})

	return &http.Server{
		Addr:              "127.0.0.1:3000",
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}
