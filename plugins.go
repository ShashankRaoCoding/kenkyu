package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"sync"
)

var pluginsDir = ".plugins"
var pluginPath = pluginsDir + "/%s/%s"
var plugins = []string{
	"kensen",
	"kenryu",
}

func pluginExists(name string) bool {
	filepath := fmt.Sprintf(pluginPath, name, name)
	if _, err := os.Stat(filepath); os.IsNotExist(err) {
		return false
	}
	return true
}

// ensures all plugins are downloaded and up to date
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

		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			ensurePlugin(name)
		}(name)
	}
	wg.Wait()
}

// ensures a single plugin is downloaded and up to date
func ensurePlugin(name string) {

	latestTag, err := getLatestTag(name)
	if err != nil {
		log.Printf("Failed to get latest tag for %s: %v", name, err)
		return
	}

	if pluginExists(name) { // Check if the plugin is already downloaded
		log.Printf("%s already exists, skipping download.", name)

		if updateExists(name, latestTag) { // check if an update exists
			log.Printf("An update for %s is available. Downloading the latest version.", name)

			downloadPlugin(name, latestTag) // download the latest version
		} else {
			log.Printf("%s is up to date.", name)
		}

	} else { // download the plugin if it doesn't exist
		log.Printf("%s does not exist, downloading.", name)
		downloadPlugin(name, latestTag) // download the plugin
	}
}

// checks if an update exists for the plugin by comparing the latest tag with the local version
func updateExists(name, latestTag string) bool {

	// local version is at pluginsDir/name/metadata.json
	localVersion := getLocalVersion(name)
	if localVersion == "" {
		return true
	}

	if latestTag != localVersion {
		return true
	}

	return false
}

// gets the local version of the plugin from pluginsDir/name/metadata.json
func getLocalVersion(name string) string {
	// read the local version from pluginsDir/name/metadata.json
	filepath := fmt.Sprintf(pluginPath, name, "metadata.json")
	file, err := os.Open(filepath)
	if err != nil {
		return ""
	}
	defer file.Close()

	var metadata struct {
		Version string `json:"version"`
	}
	err = json.NewDecoder(file).Decode(&metadata)
	if err != nil {
		return ""
	}

	return metadata.Version
}

func updateMetadata(name string, version string) error {
	metadata := struct {
		Version string `json:"version"`
	}{
		Version: version,
	}

	// Create the metadata file
	filepath := fmt.Sprintf(pluginPath, name, "metadata.json")
	file, err := os.Create(filepath)
	if err != nil {
		return err
	}
	defer file.Close()

	// Write the metadata to the file
	err = json.NewEncoder(file).Encode(metadata)
	if err != nil {
		return err
	}

	return nil
}

func startPlugins() {
	var wg sync.WaitGroup

	for _, name := range plugins {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()

			// chmod +x the plugin file if linux or darwin
			if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
				err := os.Chmod(fmt.Sprintf(pluginPath, name, name), 0755)
				if err != nil {
					log.Printf("Failed to chmod +x %s: %v", name, err)
					return
				}
			}

			ext := ""
			if runtime.GOOS == "windows" {
				ext = ".exe"
			}

			cmd := exec.Command(fmt.Sprintf(pluginPath, name, name+ext))
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			err := cmd.Run()
			if err != nil {
				log.Printf("Failed to start %s: %v", name, err)
			} else {
				log.Printf("Successfully started %s", name)
			}
		}(name)
	}
	wg.Wait()
}
