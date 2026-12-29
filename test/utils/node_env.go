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

package utils

import (
	"fmt"
	"os"
	"strconv"
)

func NodeName(nodeIndex int) string {
	return "daemonjob-k0s-worker-" + strconv.Itoa(nodeIndex)
}

func ListNodeNames() ([]string, error) {
	out, err := Run(KubectlCmd("get", "node", "-o=custom-columns=Name:.metadata.name", "--no-headers"))
	if err != nil {
		return nil, err
	}
	return LinesIntoSlices(out), nil
}

func GetJobState(namespace, name, state string) (bool, error) {
	status, err := Run(KubectlCmd("-n", namespace, "get", "job", name,
		fmt.Sprintf("-o=jsonpath={.status.conditions[?(@.type=='%s')].status}", state),
	))
	if err != nil {
		return false, err
	}
	return status == "True", nil
}

func IsEnvTrue(key string) bool {
	return os.Getenv(key) == "true"
}
