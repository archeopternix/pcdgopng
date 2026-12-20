// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	yui "github.com/archeopternix/goyui"
	"github.com/gogpu/ui/core/datatable"
	"github.com/gogpu/ui/core/scrollview"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/theme/material3"
	"github.com/gogpu/ui/widget"
)

// GoYUI's DataTable uses the same native widget but does not expose its painter.
func (a *wizard) fileTable(label string, columns []datatable.Column, cell func(int, string) string, results bool) yui.Component {
	return yui.Native(func() widget.Widget {
		p := &filePainter{DataTablePainter: material3.DataTablePainter{Theme: material3.NewDark(widget.Hex(wizardAccent))}}
		if results {
			p.results = a.rows
		}
		table := datatable.New(datatable.Columns(columns), datatable.RowCountReadonlySignal(a.count),
			datatable.SelectedRowSignal(a.selected), datatable.SelectionModeOpt(datatable.SelectionSingle),
			datatable.CellValue(cell), datatable.A11yLabel(label), datatable.PainterOpt(p))
		p.scroll = table.Children()[0].(*scrollview.Widget)
		return table
	})
}

type filePainter struct {
	material3.DataTablePainter
	scroll  *scrollview.Widget
	results []queueRow
}

// The wizard supplies its own empty state with file picker buttons.
func (*filePainter) PaintEmptyState(widget.Canvas, geometry.Rect) {}

func (p *filePainter) colors(i int) (uint32, uint32) {
	if i < 0 || i >= len(p.results) {
		return 0, 0
	}
	switch p.results[i].status {
	case "Done":
		return 0x203829, 0x6ccb5f
	case "Failed":
		return 0x452525, 0xff8585
	case "Skipped":
		return 0x1c3045, wizardAccent
	case "Warning":
		return 0x403719, 0xfce100
	}
	return 0, 0
}

func (p *filePainter) PaintRow(c widget.Canvas, s datatable.RowPaintState) {
	s.Bounds.Max.X -= p.scroll.ScrollbarInset()
	if bg, _ := p.colors(s.RowIndex); bg != 0 {
		c.DrawRect(s.Bounds, widget.Hex(bg))
		s.RowIndex = 0 // Avoid zebra striping over the status tint.
	}
	p.DataTablePainter.PaintRow(c, s)
}

func (p *filePainter) PaintCell(c widget.Canvas, s datatable.CellPaintState) {
	if _, fg := p.colors(s.RowIndex); fg != 0 {
		s.ColorScheme.CellText = widget.Hex(fg)
	}
	p.DataTablePainter.PaintCell(c, s)
}
