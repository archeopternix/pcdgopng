// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/pcdgopng/internal/convert"
	"github.com/gogpu/ui/core/datatable"
	"github.com/gogpu/ui/widget"
)

type batchView struct {
	retry           bool
	table           *datatable.Widget
	amount          yui.Value[float64]
	caption, action yui.Value[string]
	cancelEnabled   yui.Value[bool]
	folderLink      *yui.Region
}

func (a *wizard) progressPage() (yui.Component, yui.Component) {
	a.batchView = batchView{amount: yui.NewValue(0.0), caption: yui.NewValue(fmt.Sprintf("0 / %s", fileCount(len(a.rows)))),
		action: yui.NewValue("Cancel"), cancelEnabled: yui.NewValue(true),
		folderLink: yui.NewRegion(yui.Button("Open folder").TextOnly().Small().OnClick(a.openFolder))}
	a.folderLink.SetVisible(false)
	table := a.fileTable("Conversion progress", []datatable.Column{
		{Key: "status", Title: "Status", Width: 122}, {Key: "file", Title: "File"}, {Key: "output", Title: "Output"}, {Key: "progress", Title: "Progress", Width: 108},
	}, func(i int, col string) string {
		if i < 0 || i >= len(a.rows) {
			return ""
		}
		row := a.rows[i]
		switch col {
		case "status":
			switch row.status {
			case "Done":
				return "✓ Done"
			case "Failed":
				return "× Failed"
			case "Skipped":
				return "– Skipped"
			case "Warning":
				return "! Warning"
			case "Converting":
				return "● Converting"
			}
			return row.status
		case "file":
			return filepath.Base(row.source)
		case "output":
			return row.output
		case "progress":
			switch row.status {
			case "Done", "Warning":
				return "100%"
			case "Converting":
				return "Running"
			case "Queued":
				return "0%"
			}
		}
		return "—"
	}, true)
	grid := yui.WrapNative(table, func(w widget.Widget) widget.Widget { a.table = w.(*datatable.Widget); return w })
	left := yui.Button("Cancel").BindText(a.action).EnabledWhen(a.cancelEnabled).OnClick(func() {
		if a.cancelWork != nil {
			a.confirmStop(false)
			return
		}
		if a.retry {
			a.show(configure)
			return
		}
		a.rows = nil
		a.chosen = false
		a.show(addFiles)
	})
	caption := yui.Row().Children(yui.Expanded(yui.TextFunc(a.caption.Get, yui.Observe(a.caption)).Bold()),
		yui.TextFunc(func() string { return fmt.Sprintf("%.0f%%", a.amount.Get()*100) }, yui.Observe(a.amount)).Bold())
	return yui.Column().Gap(8).Children(
		yui.Expanded(section("Files", yui.Expanded(grid))), a.detailLine(), caption, yui.ProgressBarWithLabel(a.amount, false)), left
}

func (a *wizard) openFolder() {
	name := "xdg-open"
	switch runtime.GOOS {
	case "windows":
		name = "explorer.exe"
	case "darwin":
		name = "open"
	}
	path, err := filepath.Abs(a.options().Destination)
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	cmd := exec.Command(name, path)
	if err := cmd.Start(); err != nil {
		a.status.Set(err.Error())
		return
	}
	go func() { _ = cmd.Wait() }()
}

func (a *wizard) start() {
	if a.stage != configure || !a.canAdvance.Get() || !a.ready.Get() {
		return
	}
	opts := a.options()
	if err := opts.Validate(); err != nil {
		a.status.Set(err.Error())
		return
	}
	var input []convert.Discovery
	indices := make(map[string]int, len(a.rows))
	for i := range a.rows {
		row := &a.rows[i]
		indices[row.source] = i
		row.status, row.output, row.detail = "Queued", "", ""
		if len(input) == 0 || input[len(input)-1].Root != row.root {
			input = append(input, convert.Discovery{Root: row.root})
		}
		last := &input[len(input)-1]
		last.Files = append(last.Files, row.source)
	}
	a.stopping = false
	a.show(progress)
	a.status.Set("Planning output paths…")
	total := len(a.rows)
	a.async(func(ctx context.Context) func() {
		a.settings.save(opts)
		root, err := convert.WritableDestination(opts.Destination)
		var jobs []convert.PlanItem
		if err == nil {
			jobs, err = convert.PlanBatch(ctx, input, root, opts.Metadata, opts.Overwrite)
		}
		if err != nil {
			return func() { a.finishBatch(convert.Summary{NotStarted: total}, err) }
		}
		a.window.post(a.ctx, func() {
			for i, item := range jobs {
				if item.Destination != "" {
					a.rows[i].output = filepath.Base(item.Destination)
				}
			}
			a.table.InvalidateData()
		})
		started := 0
		summary := convert.ProcessWithStart(ctx, jobs, opts, func(item convert.PlanItem) {
			started++
			n := started
			a.window.post(a.ctx, func() {
				a.rows[indices[item.Source]].status = "Converting"
				if !a.stopping {
					a.status.Set(fmt.Sprintf("Converting %d of %d · %d workers", n, total, opts.Workers))
				}
				a.table.InvalidateData()
			})
		}, func(result convert.ItemResult, counts convert.Summary) {
			state, detail := rowResult(result)
			if state == "Failed" {
				log.Printf("%s: %s", result.Item.Source, detail)
			}
			a.window.post(a.ctx, func() {
				i := indices[result.Item.Source]
				a.rows[i].status, a.rows[i].detail = state, detail
				if i == a.selected.Get() {
					a.showDetail(i)
				}
				done := total - counts.NotStarted
				fraction := float64(done) / float64(total)
				a.amount.Set(fraction)
				a.caption.Set(fmt.Sprintf("%d / %s", done, fileCount(total)))
				a.table.InvalidateData()
			})
		})
		return func() { a.finishBatch(summary, nil) }
	})
}

func (a *wizard) finishBatch(s convert.Summary, err error) {
	for i := range a.rows {
		if a.rows[i].status == "Queued" {
			a.rows[i].status = "Not started"
		}
	}
	a.table.InvalidateData()
	a.retry = a.stopping || err != nil || s.Failed+s.Cancelled+s.CleanupFailed > 0
	if a.retry {
		a.action.Set("Back")
	} else {
		a.action.Set("NEW")
	}
	a.cancelEnabled.Set(true)
	a.folderLink.SetVisible(err == nil)
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Print(err)
		a.status.Set(err.Error())
		return
	}
	title := "Done."
	if a.stopping {
		title = "Cancelled."
	}
	message := fmt.Sprintf("%s %d converted, %d skipped, %d failed", title, s.Converted, s.Skipped, s.Failed)
	if s.NotStarted > 0 {
		message += fmt.Sprintf(", %d not started", s.NotStarted)
	}
	if s.Degraded > 0 {
		message += fmt.Sprintf(", %d warnings", s.Degraded)
	}
	if s.CleanupFailed > 0 {
		message += fmt.Sprintf(", %d cleanup errors", s.CleanupFailed)
	}
	a.status.Set(message + ".")
}

func rowResult(result convert.ItemResult) (string, string) {
	status := "Done"
	switch {
	case result.CleanupErr != nil || result.Status == convert.Failed:
		status = "Failed"
	case result.Status == convert.Cancelled:
		status = "Cancelled"
	case result.Status == convert.Skipped:
		status = "Skipped"
	case result.Status == convert.Degraded:
		status = "Warning"
	}
	var details []string
	if err := errors.Join(result.Err, result.CleanupErr); err != nil {
		details = append(details, err.Error())
	} else if result.Item.Destination != "" {
		details = append(details, result.Item.Destination)
	}
	details = append(details, result.Warnings...)
	return status, strings.Join(details, " | ")
}
