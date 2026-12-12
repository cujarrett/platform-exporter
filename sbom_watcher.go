package main

import (
	"context"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
)

// Trivy writes one SBOM report per container of each workload it scans.
var sbomGVR = schema.GroupVersionResource{Group: "aquasecurity.github.io", Version: "v1alpha1", Resource: "sbomreports"}

// pkgSeries holds one imagePackageInfo series' label values, in label order.
type pkgSeries [10]string

// watchSBOMs keeps imagePackageInfo in step with Trivy's SBOM reports.
// Reports total tens of MB, so the watch resumes from its last
// resourceVersion and lists again only after an error.
func (w *watcher) watchSBOMs(ctx context.Context) {
	rv := ""
	retryWatch(ctx, "SbomReport", func() error {
		var err error
		rv, err = w.doWatchSBOMs(ctx, rv)
		return err
	})
}

func (w *watcher) doWatchSBOMs(ctx context.Context, rv string) (string, error) {
	if rv == "" {
		var err error
		if rv, err = w.listSBOMs(ctx); err != nil {
			return "", err
		}
	}
	wi, err := w.client.Resource(sbomGVR).Namespace("").Watch(ctx, metav1.ListOptions{
		ResourceVersion:     rv,
		AllowWatchBookmarks: true,
	})
	if err != nil {
		return "", err
	}
	defer wi.Stop()

	for {
		select {
		case <-ctx.Done():
			return rv, nil
		case ev, ok := <-wi.ResultChan():
			if !ok {
				return rv, nil
			}
			// Usually 410 Gone: the API server no longer keeps changes that far back.
			// Returning "" makes the next attempt list every report again.
			if ev.Type == watch.Error {
				return "", apierrors.FromObject(ev.Object)
			}
			obj, ok := ev.Object.(*unstructured.Unstructured)
			if !ok {
				continue
			}
			rv = obj.GetResourceVersion()
			switch ev.Type {
			case watch.Added, watch.Modified:
				w.syncSBOM(obj)
			case watch.Deleted:
				w.deleteSBOM(obj.GetNamespace() + "/" + obj.GetName())
			}
		}
	}
}

// listSBOMs syncs every report and returns the list's resourceVersion.
// One report can pass 1MB, so small pages keep the exporter's memory flat.
func (w *watcher) listSBOMs(ctx context.Context) (string, error) {
	seen := map[string]struct{}{}
	opts := metav1.ListOptions{Limit: 10}
	for {
		list, err := w.client.Resource(sbomGVR).Namespace("").List(ctx, opts)
		if err != nil {
			return "", err
		}
		for i := range list.Items {
			obj := &list.Items[i]
			seen[obj.GetNamespace()+"/"+obj.GetName()] = struct{}{}
			w.syncSBOM(obj)
		}
		if list.GetContinue() == "" {
			w.mu.Lock()
			var stale []string
			for key := range w.sbomLive {
				if _, ok := seen[key]; !ok {
					stale = append(stale, key)
				}
			}
			w.mu.Unlock()
			for _, key := range stale {
				w.deleteSBOM(key)
			}
			return list.GetResourceVersion(), nil
		}
		opts.Continue = list.GetContinue()
	}
}

// syncSBOM sets a series for each package in the report and clears any the report no longer lists.
func (w *watcher) syncSBOM(obj *unstructured.Unstructured) {
	key := obj.GetNamespace() + "/" + obj.GetName()
	series := sbomSeries(obj)

	w.mu.Lock()
	defer w.mu.Unlock()
	for s := range w.sbomLive[key] {
		if _, ok := series[s]; !ok {
			imagePackageInfo.DeleteLabelValues(s[:]...)
		}
	}
	for s := range series {
		imagePackageInfo.WithLabelValues(s[:]...).Set(1)
	}
	w.sbomLive[key] = series
}

func (w *watcher) deleteSBOM(key string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for s := range w.sbomLive[key] {
		imagePackageInfo.DeleteLabelValues(s[:]...)
	}
	delete(w.sbomLive, key)
}

// sbomSeries returns one series per package in the report.
// Binaries and other entries with no version are skipped. A package search needs the version.
func sbomSeries(obj *unstructured.Unstructured) map[pkgSeries]struct{} {
	labels := obj.GetLabels()
	repo, _, _ := unstructured.NestedString(obj.Object, "report", "artifact", "repository")
	tag, _, _ := unstructured.NestedString(obj.Object, "report", "artifact", "tag")
	digest, _, _ := unstructured.NestedString(obj.Object, "report", "artifact", "digest")
	// NoCopy: a deep copy of the component list doubles memory for a large report.
	raw, _, _ := unstructured.NestedFieldNoCopy(obj.Object, "report", "components", "components")
	components, _ := raw.([]interface{})

	out := make(map[pkgSeries]struct{}, len(components))
	for _, c := range components {
		cm, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		name, _ := cm["name"].(string)
		version, _ := cm["version"].(string)
		if name == "" || version == "" {
			continue
		}
		out[pkgSeries{
			obj.GetNamespace(),
			labels["trivy-operator.resource.kind"],
			labels["trivy-operator.resource.name"],
			labels["trivy-operator.container.name"],
			repo, tag, digest,
			name, version, pkgType(cm),
		}] = struct{}{}
	}
	return out
}

// pkgType is the package's purl type, such as deb, apk, golang or npm.
// The OS entry has no purl, so its CycloneDX type stands in.
func pkgType(c map[string]interface{}) string {
	if purl, _ := c["purl"].(string); strings.HasPrefix(purl, "pkg:") {
		t, _, _ := strings.Cut(strings.TrimPrefix(purl, "pkg:"), "/")
		return t
	}
	t, _ := c["type"].(string)
	return t
}
