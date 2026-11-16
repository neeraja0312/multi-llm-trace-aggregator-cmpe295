package state

import (
	"encoding/json"
	"errors"

	"github.com/cockroachdb/pebble/v2"
)

type Pebble struct{ db *pebble.DB }

func Open(path string) (*Pebble, error) {
	db, err := pebble.Open(path, &pebble.Options{})
	if err != nil {
		return nil, err
	}
	return &Pebble{db: db}, nil
}

func (p *Pebble) Close() error { return p.db.Close() }

func (p *Pebble) Get(key Key) (Trace, error) {
	var trace Trace
	value, closer, err := p.db.Get(encodeKey(key))
	if errors.Is(err, pebble.ErrNotFound) {
		return trace, nil
	}
	if err != nil {
		return trace, err
	}
	defer closer.Close()
	err = json.Unmarshal(value, &trace)
	return trace, err
}

func (p *Pebble) Put(key Key, trace Trace) error {
	raw, err := json.Marshal(trace)
	if err != nil {
		return err
	}
	return p.db.Set(encodeKey(key), raw, pebble.Sync)
}

func (p *Pebble) Delete(key Key) error { return p.db.Delete(encodeKey(key), pebble.Sync) }

func (p *Pebble) Visit(fn func(Key, Trace) error) error {
	iter, err := p.db.NewIter(nil)
	if err != nil {
		return err
	}
	defer iter.Close()
	for ok := iter.First(); ok; ok = iter.Next() {
		var key Key
		if err := json.Unmarshal(iter.Key(), &key); err != nil {
			return err
		}
		value, err := iter.ValueAndErr()
		if err != nil {
			return err
		}
		var trace Trace
		if err := json.Unmarshal(value, &trace); err != nil {
			return err
		}
		if err := fn(key, trace); err != nil {
			return err
		}
	}
	return iter.Error()
}
