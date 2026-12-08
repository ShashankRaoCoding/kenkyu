package main

import "fmt" 

func main() {
	fmt.Println("Thank you for downloading kenkyu. We're installing some plugins for you. This may take a few minutes depending on your internet speed.")

	ensurePlugins()
	startPlugins()

}
