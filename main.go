package main

import (
	"github.com/ShashankRaoCoding/kumo"
	"log"
)

func main() {
	server, err := kumo.New("127.0.0.1:0")
	if err != nil {
		log.Println(err.Error())
	}

	addRoutes(server)

	log.Println(server.URL())

	server.Start()
}

func addRoutes(server *kumo.Server) {
	for i, h := range handlers {
		server.Handle(i, kumo.Guard(h))
	}
}
