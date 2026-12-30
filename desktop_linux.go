package main

import "context"

func appUsage(context.Context) []byte { return nil }

func launch(s string) error            { return nil }
func autostart(v bool) error           { return nil }
func startEnabled() bool               { return false }
func requestFloat() bool               { return false }
func notifyStatus(bool, string)        {}
func tray()                            {}
func shutdown()                        {}
func alert(s string)                   {}
func showPanel()                       {}
func childWindow()                     {}
func allowForeground()                 {}
func secureDLLs()                      {}
func hasAccount() bool                 { return false }
func readCredential() (string, string) { return "", "" }
func authWindow()                      {}
func accountName(slot int) string      { return "" }
func vault(action string, slot int, input accountInput) string {
	return "仅 Windows 版支持凭据管理"
}
