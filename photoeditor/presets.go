// SPDX-License-Identifier: GPL-2.0-only

package photoeditor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

const presetVersion = 2

type preset struct {
	Version int            `json:"version"`
	Filters []presetFilter `json:"filters"`
}

type presetFilter struct {
	ID       string          `json:"id"`
	Added    bool            `json:"added"`
	Enabled  bool            `json:"enabled"`
	Settings json.RawMessage `json:"settings"`
}

func decodePreset(data []byte, target any) error {
	if data = bytes.TrimSpace(data); len(data) == 0 || data[0] != '{' {
		return errors.New("expected a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after the JSON object")
	}
	return nil
}

func (e *PhotoEditor) savePreset() {
	if e.saving.Get() || e.ctx.Err() != nil {
		return
	}
	p := preset{Version: presetVersion, Filters: make([]presetFilter, 0, len(e.editors))}
	order := slices.Clone(e.order)
	for i := range e.editors {
		if !slices.Contains(e.order, i) {
			order = append(order, i)
		}
	}
	for row, i := range order {
		filter := e.editors[i]
		settings, err := filter.settings()
		if err == nil {
			_, err = filter.restore(settings)
		}
		if err != nil {
			e.message.Set(fmt.Sprintf("Preset settings for %s: %v", filter.Name, err))
			return
		}
		p.Filters = append(p.Filters, presetFilter{
			ID: filter.id, Added: row < len(e.order), Enabled: filter.enabled.Get(), Settings: settings,
		})
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		e.message.Set(fmt.Sprintf("Encode preset: %v", err))
		return
	}
	name, err := e.options.SavePreset(append(data, '\n'))
	if err != nil {
		e.message.Set(fmt.Sprintf("Save preset: %v", err))
	} else if name != "" {
		e.message.Set("Saved preset " + name)
	}
}

func (e *PhotoEditor) loadPreset() {
	if e.saving.Get() || e.ctx.Err() != nil {
		return
	}
	name, data, err := e.options.LoadPreset()
	if err == nil && name == "" {
		return
	}
	if err == nil {
		err = e.applyPreset(data)
	}
	if err != nil {
		e.message.Set(fmt.Sprintf("Load preset: %v", err))
		return
	}
	row := -1
	if len(e.order) > 0 {
		row = 0
	}
	e.filterListChanged(row)
	e.message.Set("Loaded preset " + name)
}

func (e *PhotoEditor) applyPreset(data []byte) error {
	var p preset
	if err := decodePreset(data, &p); err != nil {
		return err
	}
	if p.Version != 1 && p.Version != presetVersion {
		return fmt.Errorf("unsupported preset version %d", p.Version)
	}
	if p.Filters == nil {
		return errors.New("missing filter list")
	}
	order := make([]int, 0, len(e.editors))
	restore := make([]func(), len(e.editors))
	enabled := make([]bool, len(e.editors))
	for _, step := range p.Filters {
		i := slices.IndexFunc(e.editors, func(f *FilterEditor) bool { return f.id == step.ID })
		if i < 0 {
			return fmt.Errorf("unknown filter %q", step.ID)
		}
		if restore[i] != nil {
			return fmt.Errorf("duplicate filter %q", step.ID)
		}
		apply, err := e.editors[i].restore(step.Settings)
		if err != nil {
			return fmt.Errorf("%s: %w", e.editors[i].Name, err)
		}
		added := step.Added
		if p.Version == 1 {
			added = step.Enabled
		}
		if step.Enabled && !added {
			return fmt.Errorf("%s is enabled but missing from the filter list", e.editors[i].Name)
		}
		restore[i], enabled[i] = apply, step.Enabled
		if added {
			order = append(order, i)
		}
	}
	// Change the draft only after every filter has been validated.
	for i, filter := range e.editors {
		if restore[i] == nil {
			filter.reset()
		} else {
			restore[i]()
		}
		filter.enabled.Set(enabled[i])
	}
	e.order = order
	return nil
}
