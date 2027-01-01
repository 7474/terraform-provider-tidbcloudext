package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

const (
	changefeedEdit   = "/changefeeds/{changefeedId}:editDownstreamConfig"
	changefeedPause  = "/changefeeds/{changefeedId}:pause"
	changefeedResume = "/changefeeds/{changefeedId}:resume"
	changefeedScale  = "/changefeeds/{changefeedId}:scale"
)

// ERROR is not final, as the changefeed may recover.
var changefeedCheck = &stateCheck{
	path: "state", ready: []string{"RUNNING", "WARNING", "PAUSED"}, failed: []string{"FAILED"}, message: "error",
}

// changefeedDefinition describes the changefeeds of the Dedicated API and of
// the v1beta2 API, which differ mostly in names.
func changefeedDefinition(name, source string, service apispec.Service, capacity, description string) *resourceDefinition {
	edit := post(changefeedEdit)
	editable := []string{capacity}
	for _, field := range edit.spec(service).Body() {
		if field.Name != "downstream_type" && field.Name != "dry_run" {
			editable = append(editable, field.Name)
		}
	}
	return &resourceDefinition{
		name:        name,
		description: description + "\n\nChanging the configuration of a running changefeed pauses it for the time of the change.",
		service:     service,
		ids:         []string{"changefeed_id"}, idField: "id",
		create: post("/changefeeds"), createField: "changefeed",
		read: get("/changefeeds/{changefeedId}"), readQuery: map[string]string{"invalidateCache": "true"},
		delete:  remove("/changefeeds/{changefeedId}"),
		others:  []*operation{edit, post(changefeedPause), post(changefeedResume), post(changefeedScale)},
		inPlace: editable,
		check:   changefeedCheck,
		timeout: time.Hour,
		adjust: func(as attributes) attributes {
			as.get(source).require()
			if as.has("gcs") {
				// Only one of the downstream systems applies.
				as.get("gcs").computed = false
			}
			return as.without("id")
		},
		customUpdate: func(ctx context.Context, c *resourceCall) error { return updateChangefeed(ctx, c, capacity, editable) },
	}
}

func updateChangefeed(ctx context.Context, c *resourceCall, capacity string, editable []string) error {
	service := c.definition.service
	edit, pause, resume, scale := c.definition.others[0], c.definition.others[1], c.definition.others[2], c.definition.others[3]
	waitFor := func(states ...string) error {
		check := *changefeedCheck
		check.ready = states
		_, err := c.api.wait(ctx, &check, c.readObject, nil)
		return err
	}

	if c.changed(capacity) {
		if _, err := c.call(ctx, scale, encode(scale.spec(service).Body(), c.config)); err != nil {
			return err
		}
		if err := waitFor(changefeedCheck.ready...); err != nil {
			return err
		}
	}

	if !slices.ContainsFunc(editable, func(name string) bool { return name != capacity && c.changed(name) }) {
		return nil
	}
	current, err := c.readObject(ctx)
	if err != nil {
		return err
	}
	// The API changes the configuration only of a paused changefeed.
	paused := lookup(current, changefeedCheck.path) == "PAUSED"
	if !paused {
		if _, err := c.call(ctx, pause, object{}); err != nil {
			return err
		}
		if err := waitFor("PAUSED"); err != nil {
			return err
		}
	}
	_, err = c.call(ctx, edit, encode(edit.spec(service).Body(), c.config))
	if err == nil {
		err = waitFor("PAUSED")
	}
	if paused {
		return err
	}
	// Resume the changefeed even if the change failed.
	if _, resumeErr := c.call(ctx, resume, object{}); resumeErr != nil {
		return errors.Join(err, fmt.Errorf("the changefeed is paused, because it could not be resumed: %w", resumeErr))
	}
	if err != nil {
		return err
	}
	return waitFor("RUNNING", "WARNING")
}
