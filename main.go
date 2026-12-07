package main

import (
	"github.com/ShashankRaoCoding/kumo"
	"log"
)

func main() {
	server, err := kumo.New()
	if err != nil {
		log.Println(err.Error())
	}
}
