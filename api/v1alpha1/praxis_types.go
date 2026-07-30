/*
Copyright 2026.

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

package v1alpha1

import (
	"github.com/go-logr/logr"
	"github.com/google/go-cmp/cmp"
	"github.com/tkan145/praxis-operator/pkg/k8sutils"
	"github.com/tkan145/praxis-operator/version"
	v1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

const (
	PraxisOperatorVersionAnnotation        = "praxis.fast/operator-version"
	ReadyConditionType              string = "Ready"
	WarningConditionType            string = "Warning"
)

const (
	DefaultHTTPPort  int32 = 8080
	DefaultHTTPSPort int32 = 8443
)

// EDIT THIS FILE!  THIS IS SCAFFOLDING FOR YOU TO OWN!
// NOTE: json tags are required.  Any new fields you add must have json tags for the fields to be serialized.

// PraxisSpec defines the desired state of Praxis
type PraxisSpec struct {
	// INSERT ADDITIONAL SPEC FIELDS - desired state of cluster
	// Important: Run "make" to regenerate code after modifying this file

	// Number of replicas of the Praxis Deployment.
	// +optional
	Replicas *int64 `json:"replicas,omitempty"`
	// Enables/disables HPA
	//+optional
	Hpa bool `json:"hpa,omitempty"`
	// Secret reference to a Kubernetes secret containing the gateway
	// configuration. The Secret must be located in the same namespace.
	// +optional
	EmbeddedConfigurationSecretRef *v1.LocalObjectReference `json:"embeddedConfigurationSecretRef,omitempty"`
	// Kubernetes Service Account name to be used for the Praxis Deployment. The
	// Service Account must exist beforehand.
	// +optional
	ServiceAccount *string `json:"serviceAccount,omitempty"`
	// Image allows overriding the default Praxis gateway container image.
	// This setting should only be used for dev/testing purposes. Setting
	// this disables automated upgrades of the image.
	// +optional
	Image *string `json:"image,omitempty"`
	// ExposedHost is the domain name used for external access. By default no
	// external access is configured.
	// +optional
	ExposedHost *PraxisExposedHost `json:"exposedHost,omitempty"`
	// HttpsPort controls on which port Praxis should start listening for HTTPS connections. If this clashes with HTTP port it will be used only for HTTPS.
	// +optional
	HTTPSPort *int32 `json:"httpsPort,omitempty"`
	// Resources can be used to set custom compute Kubernetes Resource
	// Requirements for the Praxis deployment.
	// +optional
	Resources *v1.ResourceRequirements `json:"resources,omitempty"`
}

type PraxisExposedHost struct {
	Host string `json:"host"`
	// +optional
	TLS []networkingv1.IngressTLS `json:"tls,omitempty"`
}

// PraxisStatus defines the observed state of Praxis
type PraxisStatus struct {
	// The image being used in the Praxis deployment.
	// +optional
	Image string `json:"image,omitempty"`
	// ObservedGeneration reflects the generation of the most recently observed spec.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Represents the observations of a foo's current state.
	// Known .status.conditions.type are: "Available"
	// +patchMergeKey=type
	// +patchStrategy=merge
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty" patchStrategy:"merge" patchMergeKey:"type" protobuf:"bytes,1,rep,name=conditions"`
}

func (r *PraxisStatus) IsReady() bool {
	for i := range r.Conditions {
		if r.Conditions[i].Type == ReadyConditionType {
			return r.Conditions[i].Status == metav1.ConditionTrue
		}
	}

	return false
}

func (r *PraxisStatus) Equals(other *PraxisStatus, logger logr.Logger) bool {
	if r.Image != other.Image {
		diff := cmp.Diff(r.Image, other.Image)
		logger.V(1).Info("Image not equal", "difference", diff)
		return false
	}

	if r.ObservedGeneration != other.ObservedGeneration {
		diff := cmp.Diff(r.ObservedGeneration, other.ObservedGeneration)
		logger.V(1).Info("ObservedGeneration not equal", "difference", diff)
		return false
	}

	// Marshalling sorts by condition type
	currentMarshaledJSON, _ := k8sutils.ConditionMarshal(r.Conditions)
	otherMarshaledJSON, _ := k8sutils.ConditionMarshal(other.Conditions)
	if string(currentMarshaledJSON) != string(otherMarshaledJSON) {
		diff := cmp.Diff(string(currentMarshaledJSON), string(otherMarshaledJSON))
		logger.V(1).Info("Conditions not equal", "difference", diff)
		return false
	}

	return true
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status

// Praxis is the Schema for the praxis API
// +kubebuilder:resource:path=praxis,scope=Namespaced
// +operator-sdk:csv:customresourcedefinitions:displayName="Praxis"
type Praxis struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PraxisSpec   `json:"spec,omitempty"`
	Status PraxisStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// PraxisList contains a list of Praxis
type PraxisList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Praxis `json:"items"`
}

func (p *Praxis) GetOwnerReference() *metav1.OwnerReference {
	trueVar := true
	return &metav1.OwnerReference{
		APIVersion: GroupVersion.String(),
		Kind:       "Praxis",
		Name:       p.Name,
		UID:        p.UID,
		Controller: &trueVar,
	}
}

func (p *Praxis) UpdateOperatorVersion() bool {
	changed := false

	if p.Annotations == nil {
		p.Annotations = map[string]string{}
		changed = true
	}

	if v, ok := p.Annotations[PraxisOperatorVersionAnnotation]; !ok || v != version.Version {
		p.Annotations[PraxisOperatorVersionAnnotation] = version.Version
		changed = true
	}

	return changed
}

func (p *Praxis) Reset() { *p = Praxis{} }

func (p *Praxis) Validate() field.ErrorList {
	errors := field.ErrorList{}

	// check HTTPSPort does not conflict with default HTTPPort
	specFldPath := field.NewPath("spec")
	httpsPortFldPath := specFldPath.Child("httpsPort")

	if p.Spec.HTTPSPort != nil && *p.Spec.HTTPSPort == DefaultHTTPPort {
		errors = append(errors, field.Invalid(httpsPortFldPath, p.Spec.HTTPSPort, "HTTPS port conflicts with HTTP port"))
	}

	return errors
}

func init() {
	SchemeBuilder.Register(&Praxis{}, &PraxisList{})
}
