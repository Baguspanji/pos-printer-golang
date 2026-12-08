package main

import (
	"fmt"
	"log"
	"net/http"

	"github.com/baguspanji/pos-printer/middleware"
	"github.com/baguspanji/pos-printer/posprinter"
)

// Each route is wrapped twice: CORS answers preflight (OPTIONS) and reflects
// allowed origins, Security validates Origin / X-POS-Client /
// Content-Type / method and caps the body (Host is unrestricted).
// See middleware/security.go.
func main() {
	http.HandleFunc("/print", middleware.CORS(middleware.Security(posprinter.PrintHandler)))
	http.HandleFunc("/print-image", middleware.CORS(middleware.Security(posprinter.PrintImageHandler)))
	http.HandleFunc("/printers", middleware.CORS(middleware.Security(posprinter.PrintersHandler)))
	http.HandleFunc("/test", middleware.CORS(middleware.Security(posprinter.TestHandler)))
	http.HandleFunc("/health", middleware.CORS(middleware.Security(posprinter.HealthHandler)))

	fmt.Println("Printer middleware running on 0.0.0.0:3000")
	log.Fatal(http.ListenAndServe("0.0.0.0:3000", nil))
}
