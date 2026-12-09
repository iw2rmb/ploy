package logs

import (
	"bytes"

	domaintypes "github.com/iw2rmb/ploy/internal/domain/types"
	logstream "github.com/iw2rmb/ploy/internal/stream"
)

type stepScope struct {
	job             domaintypes.JobID
	flow, execution string
	index           int
}

type itemKey struct {
	stepScope
	id string
}

type fragmentStream struct {
	stepScope
	stream string
}

// The nonzero size gives each sequence a distinct pointer without retaining its payload.
type fragmentID struct{ _ byte }

type fragmentSequence struct {
	id   *fragmentID
	last int
	data bytes.Buffer
}

// Formatter holds incomplete Codex payloads for a job log subscription.
type Formatter struct {
	pending map[fragmentStream]*fragmentSequence
}

type Update struct {
	Summary   *Entry
	Detail    Entry
	completed *itemKey
	assembled *fragmentID
}

func (u Update) HasRemovals() bool {
	return u.completed != nil || u.assembled != nil
}

func (u Update) Removes(entry *Entry) bool {
	return entry != nil && (u.assembled != nil && u.assembled == entry.fragment ||
		u.completed != nil && entry.started != nil && *u.completed == *entry.started)
}

func (entry *Entry) Replaceable() bool {
	return entry != nil && (entry.started != nil || entry.fragment != nil)
}

func (f *Formatter) Apply(record logstream.LogRecord, migration bool) Update {
	if migration {
		if event, ok := decodeHealEvent(record.Line); ok {
			return f.eventUpdate(record, event)
		}
	}
	summary, detail := plainEntries(record, migration)
	return Update{Summary: summary, Detail: detail}
}

func (f *Formatter) eventUpdate(record logstream.LogRecord, event healEvent) Update {
	var update Update
	var fragment *fragmentID
	scope := stepScope{job: record.JobID, flow: event.flow, execution: event.execution, index: event.index}
	if event.codex {
		stream := event.stream
		if stream == "" {
			stream = record.Stream
		}
		key := fragmentStream{stepScope: scope, stream: stream}
		fragment, update.assembled = f.assemble(key, &event)
	}
	update.Summary, update.Detail = event.entries(record)
	update.Detail.fragment = fragment
	if event.itemID != "" {
		key := &itemKey{stepScope: scope, id: event.itemID}
		switch event.itemEvent {
		case "item.started":
			update.Detail.started = key
		case "item.completed":
			update.completed = key
		}
	}
	if update.Summary != nil {
		update.Summary.fragment = fragment
		update.Summary.started = update.Detail.started
	}
	return update
}

// Fragments without a contiguous sequence from part one stay visible as received.
func (f *Formatter) assemble(key fragmentStream, event *healEvent) (visible, assembled *fragmentID) {
	seq := f.pending[key]
	if event.part == 0 {
		delete(f.pending, key)
		return nil, nil
	}
	if event.part == 1 {
		if f.pending == nil {
			f.pending = make(map[fragmentStream]*fragmentSequence)
		}
		seq = &fragmentSequence{id: new(fragmentID)}
		f.pending[key] = seq
	}
	if seq == nil || event.part != seq.last+1 || event.parts != 0 && event.parts < event.part {
		delete(f.pending, key)
		return nil, nil
	}
	seq.data.WriteString(event.fragment)
	seq.last = event.part
	if event.parts != event.part {
		return seq.id, nil
	}
	delete(f.pending, key)
	if !event.setCodexItem(seq.data.Bytes()) {
		return nil, nil
	}
	return nil, seq.id
}
