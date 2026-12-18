/*
Copyright 2026 Patryk Rostkowski.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

type fakeCleanup struct{ bridge, primary bool }

func (f *fakeCleanup) DeleteBridge(context.Context, string) error { f.bridge = true; return nil }
func (f *fakeCleanup) Cleanup() error                             { f.primary = true; return nil }

func TestCleanerOnlyRunsOnUnlabeledNodes(t *testing.T) {
	for _, labeled := range []bool{true, false} {
		n := node("node1")
		if labeled {
			n.Labels = map[string]string{meta.LabelEnabled: meta.LabelEnabledValue}
		}
		done := &fakeCleanup{}
		c := &Cleaner{
			APIReader: fake.NewClientBuilder().WithObjects(n).Build(),
			NodeName:  "node1", Bridge: "br-missing", OVS: done, Primary: done,
		}
		if err := c.Run(t.Context()); err != nil {
			t.Fatal(err)
		}
		if done.bridge == labeled || done.primary == labeled {
			t.Errorf("labeled=%v: cleaned up %+v", labeled, *done)
		}
	}

	// An unknown state must never tear down a working network.
	done := &fakeCleanup{}
	c := &Cleaner{APIReader: fake.NewClientBuilder().Build(), NodeName: "node1", OVS: done, Primary: done}
	if err := c.Run(t.Context()); err == nil || done.bridge || done.primary {
		t.Errorf("must not clean up when the node cannot be read: %v %+v", err, *done)
	}
}

func TestHoldOVS(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	exists := func() bool { _, err := os.Stat(marker); return err == nil }
	ctx, cancel := context.WithCancel(t.Context())
	release := (&Cleaner{Marker: marker}).HoldOVS(ctx)

	if exists() {
		t.Error("marker must not exist while the agent runs")
	}
	cancel()
	for deadline := time.Now().Add(time.Second); !exists() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if !exists() {
		t.Error("marker must exist during shutdown")
	}
	release()
	if exists() {
		t.Error("marker must be gone after shutdown")
	}
}
