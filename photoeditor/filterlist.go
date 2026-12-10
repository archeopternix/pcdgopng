// SPDX-License-Identifier: GPL-2.0-only

package photoeditor

import (
	"slices"

	yui "github.com/archeopternix/goyui"
)

func (e *PhotoEditor) selectFilter(row int) {
	var settings yui.Component = yui.Text("Select a filter to adjust its settings.")
	var actions yui.Component
	if row >= 0 && row < len(e.order) {
		filter := e.editors[e.order[row]]
		settings = yui.Column().Gap(6).Children(yui.Text(filter.Name).Bold(), filter.Component())
		actions = yui.Column().Gap(4).Children(
			yui.CheckboxWith("Enabled", filter.enabled, yui.CheckboxOptions{OnChange: func(bool) {
				e.updateFilterRows()
				e.changed()
			}}),
			yui.Row().Gap(4).Children(
				yui.Button("Up").Small().Disabled(row == 0).OnClick(func() { e.move(-1) }),
				yui.Button("Down").Small().Disabled(row == len(e.order)-1).OnClick(func() { e.move(1) }),
				yui.Button("Remove").Small().OnClick(e.removeFilter),
			),
		)
	} else {
		row = -1
	}
	e.selected.Set(row)
	if err := e.controls.Replace(settings); err != nil {
		e.message.Set(err.Error())
	}
	if err := e.filterActions.Replace(actions); err != nil {
		e.message.Set(err.Error())
	}
}

func (e *PhotoEditor) updateFilterRows() {
	rows := make([]string, 0, len(e.order))
	for _, i := range e.order {
		filter := e.editors[i]
		label := filter.Name
		if !filter.enabled.Get() {
			label += " (off)"
		}
		rows = append(rows, label)
	}
	e.filterRows.Set(rows)
}

func (e *PhotoEditor) filterListChanged(row int) {
	e.updateFilterRows()
	e.selectFilter(row)
	e.changed()
}

func (e *PhotoEditor) addFilter(index int) {
	if e.saving.Get() || index < 0 || index >= len(e.editors) {
		return
	}
	if row := slices.Index(e.order, index); row >= 0 {
		e.selectFilter(row)
		return
	}
	e.editors[index].enabled.Set(true)
	e.order = append(e.order, index)
	e.filterListChanged(len(e.order) - 1)
}

func (e *PhotoEditor) move(delta int) {
	from := e.selected.Get()
	to := from + delta
	if e.saving.Get() || from < 0 || from >= len(e.order) || to < 0 || to >= len(e.order) {
		return
	}
	e.order[from], e.order[to] = e.order[to], e.order[from]
	e.filterListChanged(to)
}

func (e *PhotoEditor) removeFilter() {
	row := e.selected.Get()
	if e.saving.Get() || row < 0 || row >= len(e.order) {
		return
	}
	e.editors[e.order[row]].enabled.Set(false)
	e.order = slices.Delete(e.order, row, row+1)
	e.filterListChanged(min(row, len(e.order)-1))
}

func (e *PhotoEditor) reset() {
	if e.saving.Get() {
		return
	}
	for _, f := range e.editors {
		f.enabled.Set(false)
		f.reset()
	}
	e.order = e.order[:0]
	e.filterListChanged(-1)
}
