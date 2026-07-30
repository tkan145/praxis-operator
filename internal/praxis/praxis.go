package praxis

import (
	"context"

	"github.com/tkan145/praxis-operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	EmbeddedConfigurationMountPath  = "/etc/praxis"
	EmbeddedConfigurationVolumeName = "gateway-configuration-volume"
	EmbeddedConfigurationSecretKey  = "config.yaml"
)

const (
	DefaultHTTPPort    int32 = 8080
	DefaultHTTPSPort   int32 = 8443
	DefaultMetricsPort int32 = 9421
)

type Praxis struct {
	options *PraxisOptions
}

func NewPraxis(opts *PraxisOptions) *Praxis {
	return &Praxis{options: opts}
}

func Factory(ctx context.Context, cr *v1alpha1.Praxis, cl client.Client) (*Praxis, error) {
	optsProvider := NewPraxisOptionsProvider(cr, cl)
	opts, err := optsProvider.GetPraxisOptions(ctx)
	if err != nil {
		return nil, err
	}
	return NewPraxis(opts), nil
}

func (p *Praxis) deploymentVolumeMounts() []v1.VolumeMount {
	var volumeMounts []v1.VolumeMount
	if p.options.GatewayConfigurationSecret != nil {
		volumeMounts = append(volumeMounts, v1.VolumeMount{
			Name:      EmbeddedConfigurationVolumeName,
			MountPath: EmbeddedConfigurationMountPath,
			ReadOnly:  true,
		})
	}

	return volumeMounts
}

func (p *Praxis) deploymentVolumes() []v1.Volume {
	var volumes []v1.Volume
	if p.options.GatewayConfigurationSecret != nil {
		volumes = append(volumes, v1.Volume{
			Name: EmbeddedConfigurationVolumeName,
			VolumeSource: v1.VolumeSource{
				Secret: &v1.SecretVolumeSource{
					SecretName: p.options.GatewayConfigurationSecret.Name,
					Items: []v1.KeyToPath{
						{
							Key:  EmbeddedConfigurationSecretKey,
							Path: EmbeddedConfigurationSecretKey,
						},
					},
				},
			},
		})
	}

	return volumes
}

func (p *Praxis) deploymentEnv() []v1.EnvVar {
	var env []v1.EnvVar

	if p.options.GatewayConfigurationSecret != nil {
		env = append(env, v1.EnvVar{
			Name:  "PRAXIS_CONFIG_FILE",
			Value: EmbeddedConfigurationMountPath + "/" + EmbeddedConfigurationSecretKey,
		})
	}

	return env
}

func (p *Praxis) Deployment() *appsv1.Deployment {
	deployment := &appsv1.Deployment{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "apps/v1",
			Kind:       "Deployment",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      p.options.DeploymentName,
			Namespace: p.options.Namespace,
			Labels:    p.options.CommonLabels,
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: p.options.PodLabelSelector,
			},
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RollingUpdateDeploymentStrategyType,
			},
			Template: v1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      p.options.PodTemplateLabels,
					Annotations: p.podAnnotations(),
				},
				Spec: v1.PodSpec{
					ServiceAccountName: p.options.ServiceAccountName,
					Volumes:            p.deploymentVolumes(),
					Containers: []v1.Container{
						{
							Name:            p.options.DeploymentName,
							Ports:           p.containerPorts(),
							Image:           p.options.Image,
							ImagePullPolicy: v1.PullAlways, // This is different than the currently used which is IfNotPresent
							Resources:       p.options.ResourceRequirements,
							LivenessProbe:   p.livenessProbe(),
							ReadinessProbe:  p.readinessProbe(),
							VolumeMounts:    p.deploymentVolumeMounts(),
							// Env takes precedence with respect to EnvFrom on duplicated
							// var values
							Env: p.deploymentEnv(),
						},
					},
				},
			},
		},
	}

	// Only configure deployment replicas when HPA is disabled, otherwise, HPA is in charge of replicas count
	if !p.options.Hpa {
		deployment.Spec.Replicas = &p.options.Replicas
	}

	addOwnerRefToObject(deployment, *p.options.Owner)
	return deployment
}

func (p *Praxis) podAnnotations() map[string]string {
	annotations := map[string]string{
		"prometheus.io/scrape": "true",
		"prometheus.io/port":   "9421",
	}

	for key, val := range p.options.AdditionalPodAnnotations {
		annotations[key] = val
	}

	return annotations
}

func (p *Praxis) Service() *v1.Service {
	service := &v1.Service{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "v1",
			Kind:       "Service",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      p.options.ServiceName,
			Namespace: p.options.Namespace,
			Labels:    p.options.CommonLabels,
		},
		Spec: v1.ServiceSpec{
			Ports:    p.servicePorts(),
			Selector: p.options.PodLabelSelector,
		},
	}

	addOwnerRefToObject(service, *p.options.Owner)
	return service
}

func (p *Praxis) servicePorts() []v1.ServicePort {
	servicePorts := []v1.ServicePort{
		{Name: "proxy", Port: DefaultHTTPPort, Protocol: v1.ProtocolTCP, TargetPort: intstr.FromString("proxy")},
	}

	if p.options.HTTPSPort != nil {
		servicePorts = append(servicePorts,
			v1.ServicePort{Name: "httpsproxy", Port: *p.options.HTTPSPort, Protocol: v1.ProtocolTCP, TargetPort: intstr.FromString("httpsproxy")})
	}

	return servicePorts
}

func (p *Praxis) containerPorts() []v1.ContainerPort {
	ports := []v1.ContainerPort{
		{Name: "proxy", ContainerPort: DefaultHTTPPort, Protocol: v1.ProtocolTCP},
		{Name: "metrics", ContainerPort: DefaultMetricsPort, Protocol: v1.ProtocolTCP},
	}

	if p.options.HTTPSPort != nil {
		ports = append(ports,
			v1.ContainerPort{Name: "httpsproxy", ContainerPort: *p.options.HTTPSPort, Protocol: v1.ProtocolTCP})
	}

	return ports
}

func (p *Praxis) livenessProbe() *v1.Probe {
	return &v1.Probe{
		ProbeHandler: v1.ProbeHandler{
			HTTPGet: &v1.HTTPGetAction{
				Path: "/healthy",
				Port: intstr.FromInt32(8090),
			},
		},
		InitialDelaySeconds: 10,
		TimeoutSeconds:      5,
		PeriodSeconds:       10,
	}
}

func (p *Praxis) readinessProbe() *v1.Probe {
	return &v1.Probe{
		ProbeHandler: v1.ProbeHandler{
			HTTPGet: &v1.HTTPGetAction{
				Path: "/ready",
				Port: intstr.FromInt32(8090),
			},
		},
		InitialDelaySeconds: 15,
		TimeoutSeconds:      5,
		PeriodSeconds:       30,
	}
}

func (p *Praxis) Ingress() *networkingv1.Ingress {
	ingressPathType := networkingv1.PathTypeImplementationSpecific
	ingress := &networkingv1.Ingress{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "networking.k8s.io/v1",
			Kind:       "Ingress",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      p.options.DeploymentName,
			Namespace: p.options.Namespace,
			Labels:    p.options.CommonLabels,
		},
		Spec: networkingv1.IngressSpec{
			TLS: p.options.ExposedHost.TLS,
			Rules: []networkingv1.IngressRule{
				{
					Host: p.options.ExposedHost.Host,
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{
								{
									PathType: &ingressPathType,
									Backend: networkingv1.IngressBackend{
										Service: &networkingv1.IngressServiceBackend{
											Name: p.options.ServiceName,
											Port: networkingv1.ServiceBackendPort{
												Name: "proxy",
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	addOwnerRefToObject(ingress, *p.options.Owner)
	return ingress
}

func addOwnerRefToObject(o metav1.Object, owner metav1.OwnerReference) {
	o.SetOwnerReferences(append(o.GetOwnerReferences(), owner))
}
