package praxis

import (
	"context"
	"fmt"

	validator "github.com/go-playground/validator/v10"
	"github.com/tkan145/praxis-operator/api/v1alpha1"
	"github.com/tkan145/praxis-operator/pkg/helper"
	"github.com/tkan145/praxis-operator/pkg/k8sutils"
	v1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	GatewayConfigurationSecretResverAnnotation = "praxis.fast/gateway-configuration-secret-resource-version"
	APPLABEL                                   = "praxis"
)

type ExposedHost struct {
	Host string
	TLS  []networkingv1.IngressTLS
}

type PraxisOptions struct {
	Namespace                  string                 `validate:"required"`
	DeploymentName             string                 `validate:"required"`
	Owner                      *metav1.OwnerReference `validate:"required"`
	ServiceName                string                 `validate:"required"`
	Replicas                   int32
	AdditionalPodAnnotations   map[string]string `validate:"required"`
	ServiceAccountName         string            `validate:"required"`
	Image                      string            `validate:"required"`
	ExposedHost                ExposedHost       `validate:"-"`
	HTTPSPort                  *int32
	GatewayConfigurationSecret *v1.Secret              `validate:"required_without=GatewayConfigurationSecret"`
	ResourceRequirements       v1.ResourceRequirements `validate:"-"`
	Hpa                        bool
	Workers                    *int32

	CommonLabels      map[string]string `validate:"required"`
	PodTemplateLabels map[string]string `validate:"required"`
	PodLabelSelector  map[string]string `validate:"required"`
}

func NewPraxisOptions() *PraxisOptions {
	return &PraxisOptions{}
}

func (a *PraxisOptions) Validate() error {
	validate := validator.New()
	return validate.Struct(a)
}

func DefaultResourceRequirements(hpa bool) v1.ResourceRequirements {
	cpuLimits := resource.MustParse("1")
	memoryLimits := resource.MustParse("128Mi")

	cpuRequests := resource.MustParse("500m")
	memoryRequests := resource.MustParse("64Mi")

	if hpa {
		cpuRequests = cpuLimits
		memoryRequests = memoryLimits
	}

	return v1.ResourceRequirements{
		Limits: v1.ResourceList{
			v1.ResourceCPU:    cpuLimits,
			v1.ResourceMemory: memoryLimits,
		},
		Requests: v1.ResourceList{
			v1.ResourceCPU:    cpuRequests,
			v1.ResourceMemory: memoryRequests,
		},
	}
}

type PraxisOptionsProvider struct {
	PraxisCR      *v1alpha1.Praxis
	PraxisOptions *PraxisOptions
	Client        client.Client
}

func PraxisDeploymentName(cr *v1alpha1.Praxis) string {
	if cr == nil {
		return ""
	}

	return fmt.Sprintf("praxis-%s", cr.Name)
}

func NewPraxisOptionsProvider(cr *v1alpha1.Praxis, cl client.Client) *PraxisOptionsProvider {
	return &PraxisOptionsProvider{
		PraxisCR:      cr,
		PraxisOptions: NewPraxisOptions(),
		Client:        cl,
	}
}

func (p *PraxisOptionsProvider) GetPraxisOptions(ctx context.Context) (*PraxisOptions, error) {
	p.PraxisOptions.Namespace = p.PraxisCR.Namespace
	p.PraxisOptions.Owner = p.PraxisCR.GetOwnerReference()

	p.PraxisOptions.DeploymentName = PraxisDeploymentName(p.PraxisCR)
	p.PraxisOptions.ServiceName = PraxisDeploymentName(p.PraxisCR)

	p.PraxisOptions.Replicas = 1
	if p.PraxisCR.Spec.Replicas != nil {
		p.PraxisOptions.Replicas = int32(*p.PraxisCR.Spec.Replicas)
	}

	p.PraxisOptions.Hpa = p.PraxisCR.Spec.Hpa

	p.PraxisOptions.ServiceAccountName = "default"
	if p.PraxisCR.Spec.ServiceAccount != nil {
		p.PraxisOptions.ServiceAccountName = *p.PraxisCR.Spec.ServiceAccount
	}

	p.PraxisOptions.Image = GetDefaultImageVersion()
	if p.PraxisCR.Spec.Image != nil {
		p.PraxisOptions.Image = *p.PraxisCR.Spec.Image
	}

	p.PraxisOptions.PodLabelSelector = p.podLabelSelector(p.PraxisOptions.DeploymentName)
	p.PraxisOptions.CommonLabels = p.commonLabels()
	p.PraxisOptions.PodTemplateLabels = p.podTemplateLabels(p.PraxisOptions.PodLabelSelector)

	p.PraxisOptions.ExposedHost = ExposedHost{}
	if p.PraxisCR.Spec.ExposedHost != nil {
		p.PraxisOptions.ExposedHost.Host = p.PraxisCR.Spec.ExposedHost.Host
		p.PraxisOptions.ExposedHost.TLS = p.PraxisCR.Spec.ExposedHost.TLS
	}

	p.PraxisOptions.HTTPSPort = p.PraxisCR.Spec.HTTPSPort

	gatewayConfigurationSecret, err := p.getGatewayEmbeddedConfigSecret(ctx)
	if err != nil {
		return nil, err
	}
	p.PraxisOptions.GatewayConfigurationSecret = gatewayConfigurationSecret

	// Resource requirements
	resourceRequirements := DefaultResourceRequirements(p.PraxisCR.Spec.Hpa)

	// Apply Resources configuration from Praxis CR if available
	if p.PraxisCR.Spec.Resources != nil {
		resourceRequirements = *p.PraxisCR.Spec.Resources
	}
	p.PraxisOptions.ResourceRequirements = resourceRequirements

	// Annotations from user secrets. Used to rollout praxis deployment if any secrets changes
	p.PraxisOptions.AdditionalPodAnnotations = p.additionalPodAnnotations()

	return p.PraxisOptions, p.PraxisOptions.Validate()
}

func (p *PraxisOptionsProvider) additionalPodAnnotations() map[string]string {
	// gateway conf secret
	annotations := map[string]string{}

	if p.PraxisOptions.GatewayConfigurationSecret != nil {
		annotations[GatewayConfigurationSecretResverAnnotation] = p.PraxisOptions.GatewayConfigurationSecret.ResourceVersion
	}

	return annotations
}

func (p *PraxisOptionsProvider) getGatewayEmbeddedConfigSecret(ctx context.Context) (*v1.Secret, error) {
	if p.PraxisCR.Spec.EmbeddedConfigurationSecretRef == nil {
		return nil, nil
	}

	gatewayConfigSecretReference := p.PraxisCR.Spec.EmbeddedConfigurationSecretRef
	gatewayConfigSecretNamespace := p.PraxisCR.Namespace

	if gatewayConfigSecretReference.Name == "" {
		return nil, fmt.Errorf("Field 'Name' not specified for EmbeddedConfigurationSecretRef Secret Reference")
	}

	gatewayConfigSecretNamespacedName := types.NamespacedName{
		Name:      gatewayConfigSecretReference.Name,
		Namespace: gatewayConfigSecretNamespace,
	}

	gatewayConfigSecret := v1.Secret{}
	err := p.Client.Get(ctx, gatewayConfigSecretNamespacedName, &gatewayConfigSecret)
	if err != nil {
		return nil, err
	}

	secretStringData := k8sutils.SecretStringDataFromData(&gatewayConfigSecret)
	if _, ok := secretStringData[EmbeddedConfigurationSecretKey]; !ok {
		return nil, fmt.Errorf("Required key '%s' not found in secret '%s'", EmbeddedConfigurationSecretKey, gatewayConfigSecret.Name)
	}

	return &gatewayConfigSecret, err
}

func (p *PraxisOptionsProvider) commonLabels() map[string]string {
	return map[string]string{
		"app":            APPLABEL,
		"rhcl_component": "praxis",
	}
}

func (p *PraxisOptionsProvider) podTemplateLabels(labelSelector map[string]string) map[string]string {
	meteringLabels := helper.MeteringLabels(helper.ApplicationType)

	// merge maps

	result := make(map[string]string)

	for k, v := range meteringLabels {
		result[k] = v
	}

	for k, v := range labelSelector {
		result[k] = v
	}

	return result
}

func (p *PraxisOptionsProvider) podLabelSelector(deploymentName string) map[string]string {
	return map[string]string{
		"deployment": deploymentName,
	}
}
