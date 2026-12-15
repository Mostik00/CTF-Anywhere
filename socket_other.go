//go:build !linux

package main

import (
	"context"
	"errors"
	"net"
)

func dialSocket(context.Context, string) (net.Conn, error) {
	return nil, errors.New("interactive workers require Linux containers")
}
