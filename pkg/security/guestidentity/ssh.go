// Package guestidentity validates guest identifiers before external CLI use.
package guestidentity

import (
	"fmt"
	"net"
	"regexp"
)

var sshUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\$?$`)
var sshHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func ValidateSSHUser(user string) error {
	if len(user) > 256 || !sshUser.MatchString(user) {
		return fmt.Errorf("SSH guest user must be an account name without options, whitespace or delimiters")
	}
	return nil
}

func ValidateSSHHost(host string) error {
	if net.ParseIP(host) == nil && (len(host) > 253 || !sshHost.MatchString(host)) {
		return fmt.Errorf("SSH guest address must be an IP address or hostname")
	}
	return nil
}
