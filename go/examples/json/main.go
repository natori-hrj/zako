package main

import (
	"log"
	"net/http"

	zako "github.com/natori-hrj/zako/go"
)

type message struct {
	Text string `json:"text"`
}

func echo(r *zako.Request) zako.Response {
	input, err := zako.ReadJSON[message](r)
	if err != nil {
		return zako.Failure(err)
	}
	return zako.JSON(input).WithStatus(http.StatusOK)
}

func main() {
	app := zako.New()
	app.Post("/echo", echo)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
