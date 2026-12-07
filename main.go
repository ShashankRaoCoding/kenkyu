package main

import (
	"runtime" 
	"os"
	"sync"
	"log"
	"github.com/ShashankRaoCoding/kumo" 
)

var pluginsDir = "plugins"

var plugins = map[string]string{
	"kensen": "https://github.com/ShashankRaoCoding/kensen/releases/latest/download/kensen_" + runtime.GOOS + "_" + runtime.GOARCH,
	"kenryu": "https://github.com/ShashankRaoCoding/kenryu/releases/latest/download/kenryu_" + runtime.GOOS + "_" + runtime.GOARCH,
}

func main() {
	fmt.Println("Thank you for downloading kenkyu. We're installing some plugins for you. This may take a few minutes depending on your internet speed.")

	ensurePlugins()
	startPlugins() 

	server, err := kumo.NewServer()
	if err != nil {
		log.Fatalf("Failed to create server: %v", err)
	}

	err = server.Start()
	if err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
	
	
}

func pluginExists(name string) bool {
	filepath := pluginsDir + "/" + name
	if _, err := os.Stat(filepath); os.IsNotExist(err) {
		return false
	}
	return true
}

func ensurePlugins() {
	var wg sync.WaitGroup
	
	// Create the plugins directory if it doesn't exist
	if _, err := os.Stat(pluginsDir); os.IsNotExist(err) {
		err := os.Mkdir(pluginsDir, 0755)
		if err != nil {
			log.Fatalf("Failed to create plugins directory: %v", err)
		}
	}

	for name, url := range plugins {
		wg.Add(1)
		go func() {
			// Check if the plugin already exists
			if pluginExists(name) {
				log.Printf("%s already exists, skipping download.", name)
				wg.Done()
				return
			}

			// download plugin 
			defer wg.Done()
			downloadPlugin(name, url)
		}()
	}
	wg.Wait()
} 

func downloadPlugin(name, url string) {

	filepath := pluginsDir + "/" + name
	err := downloadFile(filepath, url)
	if err != nil {
		log.Printf("Failed to download %s: %v", name, err)
	} else {
		log.Printf("Successfully downloaded %s", name)
	}
}

func downloadFile(filepath string, url string) error {
	// Create the file
	out, err := os.Create(filepath)
	if err != nil {
		return err
	}
	defer out.Close()

	// Get the data
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Write the body to file
	_, err = io.Copy(out, resp.Body)
	if err != nil {
		return err
	}

	return nil
}

func startPlugins() {
	var wg sync.WaitGroup

	for name := range plugins {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command("./" + pluginsDir + "/" + name)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			err := cmd.Run()
			if err != nil {
				log.Printf("Failed to start %s: %v", name, err)
			} else {
				log.Printf("Successfully started %s", name)
			}
		}()
	}
	wg.Wait()
}