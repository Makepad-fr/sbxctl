package main

import "context"

func withEndpoint(_ context.Context, config endpointConfig, action func(string) error) error {
	return action(config.Socket)
}
