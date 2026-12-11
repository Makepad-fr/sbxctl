package main

import (
	"context"
	"errors"
	"strconv"
	"time"

	sbx "github.com/docker/sandbox-sdk/go"
)

func (a application) portCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl port ls SANDBOX | sbxctl port publish|inspect|rm SANDBOX PORT"
	if len(args) < 2 {
		return nil, errors.New(usage)
	}
	var number int
	switch args[0] {
	case "ls":
		if len(args) != 2 {
			return nil, errors.New(usage)
		}
	case "publish", "inspect", "rm":
		if len(args) != 3 {
			return nil, errors.New(usage)
		}
		var err error
		number, err = strconv.Atoi(args[2])
		if err != nil || number < 1 || number > 65535 {
			return nil, errors.New("port must be a whole number from 1 to 65535")
		}
	default:
		return nil, errors.New(usage)
	}

	return managementAction(30*time.Second, func(ctx context.Context, sdk *sbx.Client) error {
		sandbox, err := findSandbox(ctx, sdk, args[1])
		if err != nil {
			return err
		}
		switch args[0] {
		case "ls":
			items := []sbx.Port{}
			for port, err := range sandbox.ListPorts(ctx, sbx.PortListOptions{}) {
				if err != nil {
					return err
				}
				items = append(items, port)
			}
			return a.printJSON(items)
		case "publish":
			port, err := sandbox.CreatePort(ctx, number)
			if err != nil {
				return err
			}
			return a.printJSON(port)
		case "inspect":
			port, err := sandbox.GetPort(ctx, number)
			if err != nil {
				return err
			}
			return a.printJSON(port)
		default:
			return sandbox.DeletePort(ctx, number)
		}
	}), nil
}

func (a application) volumeCommand(args []string) (sdkCommand, error) {
	const usage = "usage: sbxctl volume ls | create NAME | inspect ID | rename ID NAME | rm ID"
	if len(args) == 0 {
		return nil, errors.New(usage)
	}
	switch args[0] {
	case "ls":
		if len(args) != 1 {
			return nil, errors.New(usage)
		}
	case "create", "inspect", "rm":
		if len(args) != 2 || args[1] == "" {
			return nil, errors.New(usage)
		}
	case "rename":
		if len(args) != 3 || args[1] == "" || args[2] == "" {
			return nil, errors.New(usage)
		}
	default:
		return nil, errors.New(usage)
	}

	return managementAction(time.Minute, func(ctx context.Context, sdk *sbx.Client) error {
		switch args[0] {
		case "ls":
			items := []sbx.VolumeInfo{}
			for volume, err := range sdk.Volumes.List(ctx, sbx.VolumeListOptions{}) {
				if err != nil {
					return err
				}
				items = append(items, volume.Info())
			}
			return a.printJSON(items)
		case "create":
			volume, err := sdk.Volumes.Create(ctx, args[1])
			if err != nil {
				return err
			}
			return a.printJSON(volume.Info())
		case "rm":
			return sdk.Volumes.Delete(ctx, args[1])
		}
		volume, err := sdk.Volumes.Get(ctx, args[1])
		if err != nil {
			return err
		}
		if args[0] == "rename" {
			if err := volume.Update(ctx, sbx.VolumePatch{DisplayName: args[2]}); err != nil {
				return err
			}
		}
		return a.printJSON(volume.Info())
	}), nil
}
