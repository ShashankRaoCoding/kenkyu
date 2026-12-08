package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sync"
)

var pluginsDir = ".plugins"
var baseURL = "https://github.com/ShashankRaoCoding/%s/releases/latest/download/%s"
var plugins = []string{
	"kensen",
	"kenryu",
}

func longify_name(name string) string {
	// Append OS and architecture to the plugin name
	name += "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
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

	for _, name := range plugins {

		// Append OS and architecture to the plugin name
		// Create URL
		long_name := longify_name(name)
		url := fmt.Sprintf(baseURL, name, long_name)

		// start downloads
		wg.Add(1)
		go func() {
			// Check if the plugin already exists
			if pluginExists(long_name) {
				log.Printf("%s already exists, skipping download.", name)

				// check if an update exists 
				if updateExists(name, long_name) {
					log.Printf("An update for %s is available. Downloading the latest version.", name)
					downloadPlugin(name, url)
				} else {
					log.Printf("%s is up to date.", name)
				}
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

func updateExists(name, long_name string) bool {
	// Create URL for the latest release
	url := fmt.Sprintf(baseURL, name, long_name)

	// Send a HEAD request to check if the file exists
	resp, err := http.Head(url)
	if err != nil {
		log.Printf("Failed to check for updates for %s: %v", name, err)
		return false
	}
	defer resp.Body.Close()

	// If the status code is 200, the file exists and an update is available
	return resp.StatusCode == http.StatusOK
}

func downloadPlugin(name, url string) {

	filepath := pluginsDir + "/" + longify_name(name)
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

			name := longify_name(plugins[name])

			// chmod +x the plugin file if linux or darwin
			if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
				err := os.Chmod(pluginsDir+"/"+name, 0755)
				if err != nil {
					log.Printf("Failed to chmod +x %s: %v", name, err)
					return
				}
			}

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
