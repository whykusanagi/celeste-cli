//go:build !unix && !windows

package server

import "os"

func openTokenSource(*os.Root) (*os.File, error) { return nil, errTokenSource }
