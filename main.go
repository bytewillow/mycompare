// MyCompare is a file and folder comparison tool, written with MyGo's native UI.
//
//	mycompare                      open the start page, or the tabs of
//	                                the last run, if any were saved
//	mycompare LEFT RIGHT           compare two files or two folders
//	mycompare LEFT RIGHT BASE [OUT] three-way merge
package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mycompare/internal/store"
)

func main() {
	app := &App{debugFrames: os.Getenv("MYCOMPARE_DEBUG_FRAMES") != ""}
	args := os.Args[1:]
	mygo.App.WhenReady(func() {
		if dir, err := mygo.App.Path(mygo.PathUserData); err == nil {
			app.store = store.Open(dir)
			if app.store.CorruptBackup != "" {
				log.Println("mycompare: could not read saved settings, starting fresh; the unreadable file was kept at", app.store.CorruptBackup)
				app.toast("无法读取上次保存的设置，已从空白状态启动；损坏的文件已备份在 " + app.store.CorruptBackup)
			}
		} else {
			log.Println("mycompare: no user data directory, sessions and recents will not be saved:", err)
		}
		app.restoreAppearance()
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "MyCompare",
			Width:     1280,
			Height:    820,
			MinWidth:  760,
			MinHeight: 480,
			Content:   ui.View(app.view),
		})
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { app.persist() })
		if len(args) > 0 {
			app.openArgs(args)
		} else if app.restoreOnStartup() {
			app.restoreSession()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
