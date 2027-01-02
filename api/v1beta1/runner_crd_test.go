// SPDX-License-Identifier: MIT

package v1beta1

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/validation"
	"sigs.k8s.io/yaml"
)

func TestRunnerCRDSelectableFields(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "config", "crd", "bases", "garm-operator.mercedes-benz.com_runners.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var external apiextensionsv1.CustomResourceDefinition
	if err := yaml.UnmarshalStrict(data, &external); err != nil {
		t.Fatal(err)
	}

	var got []apiextensionsv1.SelectableField
	for _, version := range external.Spec.Versions {
		if version.Name == GroupVersion.Version {
			got = version.SelectableFields
		}
	}
	want := []apiextensionsv1.SelectableField{{JSONPath: ".status.poolId"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selectable fields = %v, want %v", got, want)
	}

	// the API server rejects selectable fields which don't match the schema
	apiextensionsv1.SetDefaults_CustomResourceDefinition(&external)
	var crd apiextensions.CustomResourceDefinition
	if err := apiextensionsv1.Convert_v1_CustomResourceDefinition_To_apiextensions_CustomResourceDefinition(&external, &crd, nil); err != nil {
		t.Fatal(err)
	}
	crd.Status.StoredVersions = []string{GroupVersion.Version}
	if errs := validation.ValidateCustomResourceDefinition(context.Background(), &crd); len(errs) != 0 {
		t.Fatalf("invalid Runner CRD: %v", errs.ToAggregate())
	}
}
