//go:build windows

package main

import (
	"os/user"

	"golang.org/x/sys/windows"
)

const localSystemSID = "S-1-5-18"

// noConsoleSession is what WTSGetActiveConsoleSessionId returns when no
// session is attached to the physical console.
const noConsoleSession = 0xFFFFFFFF

// activeConsoleUser returns DOMAIN\user for whoever is signed in at the PC's
// console, which is who per-person monitoring config applies to. The agent
// runs as LocalSystem, so its own account says nothing about the person
// using the PC.
func activeConsoleUser() string {
	if session := windows.WTSGetActiveConsoleSessionId(); session != noConsoleSession {
		var token windows.Token
		if err := windows.WTSQueryUserToken(session, &token); err == nil {
			defer token.Close()
			if tu, err := token.GetTokenUser(); err == nil {
				if account, domain, _, err := tu.User.Sid.LookupAccount(""); err == nil {
					return domain + `\` + account
				}
			}
		}
	}
	// WTSQueryUserToken needs LocalSystem's SeTcbPrivilege, so it fails in a
	// console (development) run, where the agent's own account is the person
	// at the keyboard. As LocalSystem with nobody signed in, report nobody
	// rather than the service account.
	if u, err := user.Current(); err == nil && u.Uid != localSystemSID {
		return u.Username
	}
	return ""
}
