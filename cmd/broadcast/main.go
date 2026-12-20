// Copyright 2026 berquerant.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/berquerant/daemonjob/internal/broadcast"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

const defaultBroadcastTimeout = 5 * time.Minute

var errInvalidTimeout = errors.New("invalid timeout")

func validateTimeout(timeout time.Duration) error {
	if timeout < 0 {
		return fmt.Errorf("%w %s: must be non-negative", errInvalidTimeout, timeout)
	}
	return nil
}

func main() {
	var timeout time.Duration
	flag.DurationVar(&timeout, "timeout", defaultBroadcastTimeout,
		"Maximum duration for broadcast execution (0 disables timeout).")
	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	log := ctrl.Log.WithName("broadcast-main")

	if err := run(timeout); err != nil {
		log.Error(err, "Broadcast job failed")
		broadcast.WriteTerminationLog(err.Error())
		os.Exit(1)
	}

	log.Info("Broadcast job completed successfully")
}

func run(timeout time.Duration) error {
	if err := validateTimeout(timeout); err != nil {
		return err
	}

	cfg, err := broadcast.LoadConfigFromEnv()
	if err != nil {
		return err
	}

	runner, err := broadcast.NewRunner(cfg)
	if err != nil {
		return err
	}

	ctx := ctrl.SetupSignalHandler()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	return runner.Run(ctx)
}
