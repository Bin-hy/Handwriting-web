package main

import (
	"log"
	"net/http"
	"os"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
)

// fake-s3 is a local development S3-compatible server.
func main() {
	backend := s3mem.New()
	for _, bucket := range os.Args[1:] {
		if err := backend.CreateBucket(bucket); err != nil {
			log.Fatalf("create bucket %s: %v", bucket, err)
		}
	}
	faker := gofakes3.New(backend)

	addr := ":9000"
	if port := os.Getenv("PORT"); port != "" {
		addr = ":" + port
	}
	log.Printf("fake s3 listening on %s buckets=%v", addr, os.Args[1:])
	log.Fatal(http.ListenAndServe(addr, faker.Server()))
}
