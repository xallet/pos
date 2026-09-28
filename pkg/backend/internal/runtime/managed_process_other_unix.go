//go:build !windows && !darwin && !linux

package runtime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func managedProcessIdentity(pid int) (string, error) {
	output, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=", "-o", "command=").Output()
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(output))
	if value == "" {
		return "", errors.New("managed process is not visible")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value))), nil
}
