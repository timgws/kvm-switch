package main

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

func serveHome(w http.ResponseWriter, r *http.Request) {
	debugLog("%s %s", r.Method, r.URL.Path)
	if r.URL.Path != "/" {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	http.ServeFile(w, r, "home.html")
}

func serveLayout(w http.ResponseWriter, r *http.Request) {
	debugLog("%s %s", r.Method, r.URL.Path)
	w.Header().Add("Content-Type", "application/json")

	err := json.NewEncoder(w).Encode(activeLayout.Load())
	if err != nil {
		log.Println(err)
	}
}

func serveDriverStatus(w http.ResponseWriter, r *http.Request) {
	debugLog("%s %s", r.Method, r.URL.Path)
	w.Header().Add("Content-Type", "application/json")

	drivers, _ := json.Marshal(Drivers)

	_, err := w.Write(drivers)
	if err != nil {
		log.Println(err)
	}
}

func serveRefreshStatus(w http.ResponseWriter, r *http.Request) {
	debugLog("%s %s", r.Method, r.URL.Path)
	for _, driver := range Drivers.Drivers {
		driver.GetStatus()
	}
}

func serveSwap(w http.ResponseWriter, r *http.Request) {
	layout := activeLayout.Load()
	actions, _ := layout.FindActions("home-computer", "left")
	layout.Effect(actions)

	time.Sleep(500 * time.Millisecond)
}

func serveAction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	direction := r.PathValue("direction")

	layout := activeLayout.Load()
	actions, _ := layout.FindActions(name, direction)
	layout.Effect(actions)

	time.Sleep(500 * time.Millisecond)
}
