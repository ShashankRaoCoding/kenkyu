package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"runtime"
)

var api = "https://api.github.com/repos/ShashankRaoCoding/%s/releases/latest"
var downloadURL = "https://github.com/ShashankRaoCoding/%s/releases/download/%s/%s_%s_%s_%s"

func getLatestTag(name string) (string, error) {
	resp, err := http.Get(fmt.Sprintf(api, name))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var releaseData struct {
		TagName string `json:"tag_name"`
	}
	err = json.NewDecoder(resp.Body).Decode(&releaseData)
	if err != nil {
		return "", err
	}

	return releaseData.TagName, nil
}

// downloads the tagged version of the plugin from GitHub
func downloadPlugin(name string, tag string) error {

	latestDownloadURL := fmt.Sprintf(
		downloadURL,
		name, tag, name, tag, runtime.GOOS, runtime.GOARCH,
	)

	filepath := fmt.Sprintf(pluginPath, name, name)

	// Create the file and directory if it doesn't exist
	err := os.MkdirAll(fmt.Sprintf(pluginPath, name, ""), os.ModePerm)
	if err != nil {
		return err
	}

	out, err := os.Create(filepath)
	if err != nil {
		return err
	}
	defer out.Close()

	log.Println("Downloading from: ", latestDownloadURL)

	// Get the data
	resp, err := http.Get(latestDownloadURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Write the body to file
	_, err = io.Copy(out, resp.Body)
	if err != nil {
		return err
	}

	updateMetadata(name, tag)

	return nil
}
