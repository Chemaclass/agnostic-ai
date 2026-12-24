//go:build !linux || !cgo || gtk3 || android || server || purego

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func listScreens(app *application.App) []*application.Screen { return app.Screen.GetAll() }

// inPoints changes nothing here: Wails counts a window's place as its size.
func inPoints(window application.Window) application.Window { return window }
