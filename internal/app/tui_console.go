package app

import "fmt"

// lobbyConsoleSend writes one command to the console of the running server.
func lobbyConsoleSend(name, command string) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}
	if !runningNow(s, inst) {
		return "", fmt.Errorf("%s is not running: start it first", inst.Name)
	}
	if err := sendConsole(inst, command); err != nil {
		return "", err
	}
	return "sent: " + command, nil
}
