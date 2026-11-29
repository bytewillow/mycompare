// icons centralizes the SVGs MyCompare's UI draws, so every file reaches
// for one name here instead of importing the Lucide package directly:
// swapping an icon, or the whole icon set, stays a one-file change.
package main

import "github.com/Cyenoch/mygoicons/lucide"
import "github.com/egoist/mygo/ui"

var icons = struct {
	// Chrome: the tab bar, window-level actions.
	Plus  *ui.SVG // new tab
	Close *ui.SVG // close tab / dialog
	Home  *ui.SVG // start page

	// Appearance.
	Sun     *ui.SVG
	Moon    *ui.SVG
	Monitor *ui.SVG

	// Path fields and file actions.
	Browse      *ui.SVG // "..." open file/folder picker
	Swap        *ui.SVG // ⇄ swap left/right
	RefreshCW   *ui.SVG // reload / rescan
	ShowInFiles *ui.SVG // reveal in file manager

	// Save and export.
	Save       *ui.SVG
	FileOutput *ui.SVG // export report
	Download   *ui.SVG // load a saved rule set

	// Navigation between differences.
	ChevronUp   *ui.SVG
	ChevronDown *ui.SVG

	// Folder compare & sync.
	FolderSync   *ui.SVG // sync…
	Copy         *ui.SVG
	Trash        *ui.SVG
	ChevronsDown *ui.SVG // expand all
	ChevronsUp   *ui.SVG // collapse all
	Search       *ui.SVG
	ListFilter   *ui.SVG
	SquareX      *ui.SVG // clear selection / stop
	Play         *ui.SVG // execute plan
	Check        *ui.SVG // apply
	Settings2    *ui.SVG // more rules…
	FileArchive  *ui.SVG // archives as folders

	// Merge.
	GitMerge   *ui.SVG
	ArrowLeft  *ui.SVG // take left
	ArrowRight *ui.SVG // take right
	Combine    *ui.SVG // take both

	// Modes (home cards, recent list badges).
	FileText  *ui.SVG
	Folders   *ui.SVG
	Binary    *ui.SVG
	ImageIcon *ui.SVG
	TableIcon *ui.SVG

	// Status / misc.
	Info          *ui.SVG
	AlertTriangle *ui.SVG
	Eye           *ui.SVG
	History       *ui.SVG
	Star          *ui.SVG
}{
	Plus:  lucide.Plus(),
	Close: lucide.X(),
	Home:  lucide.Home(),

	Sun:     lucide.Sun(),
	Moon:    lucide.Moon(),
	Monitor: lucide.MonitorSmartphone(),

	Browse:      lucide.FolderOpen(),
	Swap:        lucide.ArrowLeftRight(),
	RefreshCW:   lucide.RefreshCw(),
	ShowInFiles: lucide.FolderSearch(),

	Save:       lucide.Save(),
	FileOutput: lucide.FileOutput(),
	Download:   lucide.Download(),

	ChevronUp:   lucide.ChevronUp(),
	ChevronDown: lucide.ChevronDown(),

	FolderSync:   lucide.FolderSync(),
	Copy:         lucide.Copy(),
	Trash:        lucide.Trash2(),
	ChevronsDown: lucide.ChevronsDown(),
	ChevronsUp:   lucide.ChevronsUp(),
	Search:       lucide.Search(),
	ListFilter:   lucide.ListFilter(),
	SquareX:      lucide.SquareX(),
	Play:         lucide.Play(),
	Check:        lucide.Check(),
	Settings2:    lucide.Settings2(),
	FileArchive:  lucide.FileArchive(),

	GitMerge:   lucide.GitMerge(),
	ArrowLeft:  lucide.ArrowLeft(),
	ArrowRight: lucide.ArrowRight(),
	Combine:    lucide.Combine(),

	FileText:  lucide.FileText(),
	Folders:   lucide.Folders(),
	Binary:    lucide.Binary(),
	ImageIcon: lucide.Image(),
	TableIcon: lucide.Table(),

	Info:          lucide.Info(),
	AlertTriangle: lucide.TriangleAlert(),
	Eye:           lucide.Eye(),
	History:       lucide.History(),
	Star:          lucide.Star(),
}
