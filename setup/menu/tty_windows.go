package main

import "errors"

// pa-menu runs on the stick, a Linux console. The setup module is also tested on Windows,
// where there is nothing to draw on: the pocketagent script would fall back to whiptail.
func interact(*model) (string, error) {
	return "", errors.New("pa-menu draws on a Linux terminal only")
}
