package notify

import (
	"regexp"
	"slices"
	"sort"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/notify/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/inbox"
)

var consumerKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{1,159}$`)

type orderedConsumer struct {
	order    int
	consumer Consumer
}

type consumerRegistry struct{ specs []orderedConsumer }

func cloneConsumer(c Consumer) Consumer {
	c.Events = slices.Clone(c.Events)
	return c
}

// Base subscriptions are capability-owned. Extensions can only add source-event subscriptions: a new
// group, or more events in an existing group (native or registered) of the same name AND order, so the
// deployed queue catalog keeps its names when an owner system registers events (NDC-MKG-NOTIFY-REG).
func newConsumerRegistry(base []orderedConsumer, registrations []port.ConsumerRegistration) *consumerRegistry {
	result := map[string]orderedConsumer{}
	nativeEvents := map[string]bool{}
	for _, sp := range base {
		c := sp.consumer
		if _, ok := result[c.Name]; ok {
			panic("notify: duplicate base consumer " + c.Name)
		}
		result[c.Name] = orderedConsumer{order: sp.order, consumer: cloneConsumer(c)}
		for _, e := range c.Events {
			nativeEvents[e] = true
		}
	}
	for _, registration := range registrations {
		for _, d := range registration.Definitions {
			for _, e := range d.Events {
				if nativeEvents[e] {
					panic("notify: reserved consumer event " + e)
				}
			}
			if len(d.Events) == 0 {
				panic("notify: invalid consumer " + d.Name)
			}
			if prev, ok := result[d.Name]; ok {
				if prev.order != d.Order {
					panic("notify: duplicate or reserved consumer " + d.Name)
				}
				prev.consumer.Events = append(prev.consumer.Events, d.Events...)
				result[d.Name] = prev
				continue
			}
			result[d.Name] = orderedConsumer{order: d.Order, consumer: Consumer{Name: d.Name, Events: slices.Clone(d.Events)}}
		}
	}
	r := &consumerRegistry{}
	orders, events := map[int]bool{}, map[string]bool{}
	for _, sp := range result {
		c := sp.consumer
		if !consumerKeyPattern.MatchString(c.Name) || sp.order < 1 || sp.order > 65535 || orders[sp.order] || len(c.Events) == 0 {
			panic("notify: invalid consumer " + c.Name)
		}
		orders[sp.order] = true
		for _, e := range c.Events {
			if !consumerKeyPattern.MatchString(e) || events[e] {
				panic("notify: invalid or duplicate consumer event " + e)
			}
			events[e] = true
		}
		r.specs = append(r.specs, sp)
	}
	sort.Slice(r.specs, func(i, j int) bool { return r.specs[i].order < r.specs[j].order })
	return r
}

func (r *consumerRegistry) consumers(source inbox.Handler) []Consumer {
	out := make([]Consumer, len(r.specs))
	for i, sp := range r.specs {
		out[i] = cloneConsumer(sp.consumer)
		if out[i].Handler == nil {
			out[i].Handler = source
		}
	}
	return out
}
