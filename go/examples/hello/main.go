package main

import (
	"log"

	zako "github.com/natori-hrj/zako/go"
)

func main() {
	app := zako.New()

	app.Get("/hello", func(r *zako.Request) zako.Response {
		return zako.Text("hello, zako!")
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
