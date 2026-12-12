package main

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func makeSBOM(name string, components ...map[string]interface{}) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{Object: map[string]interface{}{}}
	obj.SetName(name)
	obj.SetNamespace("my-app")
	obj.SetLabels(map[string]string{
		"trivy-operator.resource.kind":  "ReplicaSet",
		"trivy-operator.resource.name":  "my-api-7d9f",
		"trivy-operator.container.name": "api",
	})
	_ = unstructured.SetNestedStringMap(obj.Object, map[string]string{
		"repository": "cujarrett/my-api",
		"tag":        "sha-abc",
		"digest":     "sha256:1111",
	}, "report", "artifact")
	list := make([]interface{}, len(components))
	for i, c := range components {
		list[i] = c
	}
	_ = unstructured.SetNestedSlice(obj.Object, list, "report", "components", "components")
	return obj
}

func TestSBOMSeries(t *testing.T) {
	obj := makeSBOM("r",
		map[string]interface{}{"name": "libssl3", "version": "3.5.4-1", "purl": "pkg:deb/debian/libssl3@3.5.4-1?arch=arm64"},
		map[string]interface{}{"name": "debian", "version": "13.2", "type": "operating-system"},
		map[string]interface{}{"name": "usr/bin/app", "type": "application"},
		// npm can list one package@version at several paths. It is one series.
		map[string]interface{}{"name": "ms", "version": "2.1.3", "purl": "pkg:npm/ms@2.1.3"},
		map[string]interface{}{"name": "ms", "version": "2.1.3", "purl": "pkg:npm/ms@2.1.3"},
	)

	got := sbomSeries(obj)
	base := [7]string{"my-app", "ReplicaSet", "my-api-7d9f", "api", "cujarrett/my-api", "sha-abc", "sha256:1111"}
	want := []pkgSeries{
		series(base, "libssl3", "3.5.4-1", "deb"),
		series(base, "debian", "13.2", "operating-system"),
		series(base, "ms", "2.1.3", "npm"),
	}
	if len(got) != len(want) {
		t.Fatalf("got %d series, want %d: %v", len(got), len(want), got)
	}
	for _, s := range want {
		if _, ok := got[s]; !ok {
			t.Errorf("missing series %v", s)
		}
	}
}

func series(base [7]string, name, version, typ string) pkgSeries {
	var s pkgSeries
	copy(s[:], base[:])
	s[7], s[8], s[9] = name, version, typ
	return s
}

func TestSyncSBOMReplacesAndDeletes(t *testing.T) {
	imagePackageInfo.Reset()
	w := newWatcher(nil)

	w.syncSBOM(makeSBOM("r",
		map[string]interface{}{"name": "openssl", "version": "3.5.4", "purl": "pkg:apk/alpine/openssl@3.5.4"},
		map[string]interface{}{"name": "zlib", "version": "1.3.1", "purl": "pkg:apk/alpine/zlib@1.3.1"},
	))
	if n := testutil.CollectAndCount(imagePackageInfo); n != 2 {
		t.Fatalf("after first sync: %d series, want 2", n)
	}

	// A rescan after an openssl bump replaces its series rather than adding one.
	w.syncSBOM(makeSBOM("r",
		map[string]interface{}{"name": "openssl", "version": "3.5.5", "purl": "pkg:apk/alpine/openssl@3.5.5"},
		map[string]interface{}{"name": "zlib", "version": "1.3.1", "purl": "pkg:apk/alpine/zlib@1.3.1"},
	))
	if n := testutil.CollectAndCount(imagePackageInfo); n != 2 {
		t.Fatalf("after rescan: %d series, want 2", n)
	}

	w.deleteSBOM("my-app/r")
	if n := testutil.CollectAndCount(imagePackageInfo); n != 0 {
		t.Fatalf("after delete: %d series, want 0", n)
	}
}
