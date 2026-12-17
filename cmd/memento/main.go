package main

import (
	"log"
	"os"

	"github.com/chancelyg/memento/internal/app"
)

func main() {
	if err := app.Run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
