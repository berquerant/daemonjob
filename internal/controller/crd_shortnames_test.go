/*
Copyright 2026 berquerant.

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

package controller

import (
	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/client-go/discovery"
)

var _ = Describe("CRD shortNames", func() {
	It("exposes expected shortNames via discovery API", func() {
		discoveryClient, err := discovery.NewDiscoveryClientForConfig(cfg)
		Expect(err).NotTo(HaveOccurred())

		resourceList, err := discoveryClient.ServerResourcesForGroupVersion(daemonjobv1.GroupVersion.String())
		Expect(err).NotTo(HaveOccurred())

		shortNamesByPlural := make(map[string][]string, len(resourceList.APIResources))
		for _, res := range resourceList.APIResources {
			shortNamesByPlural[res.Name] = res.ShortNames
		}

		tests := []struct {
			plural     string
			shortNames []string
		}{
			{plural: "daemonjobs", shortNames: []string{"dj"}},
			{plural: "daemoncronjobs", shortNames: []string{"dcj"}},
			{plural: "daemoncronjobsets", shortNames: []string{"dcjs"}},
		}
		for _, tc := range tests {
			Expect(shortNamesByPlural).To(HaveKeyWithValue(tc.plural, tc.shortNames))
		}
	})
})
