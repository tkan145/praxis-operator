package controller

import (
	"context"

	"github.com/go-logr/logr"
	"github.com/tkan145/praxis-operator/api/v1alpha1"
	"github.com/tkan145/praxis-operator/internal/praxis"
	"github.com/tkan145/praxis-operator/internal/reconcilers"
	"github.com/tkan145/praxis-operator/pkg/k8sutils"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	hpa "k8s.io/api/autoscaling/v2"
)

type PraxisLogicReconciler struct {
	reconcilers.BaseReconciler
	PraxisCR *v1alpha1.Praxis
}

func NewPraxisLogicReconciler(b reconcilers.BaseReconciler, cr *v1alpha1.Praxis) PraxisLogicReconciler {
	return PraxisLogicReconciler{
		BaseReconciler: b,
		PraxisCR:       cr,
	}
}

func (r *PraxisLogicReconciler) Reconcile(ctx context.Context) (reconcile.Result, error) {
	res, err := r.reconcilePraxisCR(ctx)
	if err != nil {
		return ctrl.Result{}, err
	}
	if res.Requeue {
		return res, nil
	}

	err = r.validatePraxisCR(ctx)
	if err != nil {
		return reconcile.Result{}, err
	}

	praxisFactory, err := praxis.Factory(ctx, r.PraxisCR, r.Client())
	if err != nil {
		return reconcile.Result{}, err
	}

	//
	// Gateway deployment
	//
	deploymentMutators := make([]reconcilers.DeploymentMutateFn, 0)
	if !r.PraxisCR.Spec.Hpa {
		deploymentMutators = append(deploymentMutators, reconcilers.DeploymentReplicasMutator)
	}

	deploymentMutators = append(deploymentMutators,
		reconcilers.DeploymentImageMutator,
		reconcilers.DeploymentServiceAccountNameMutator,
		reconcilers.DeploymentEnvVarsMutator,
		reconcilers.DeploymentResourceMutator,
		reconcilers.DeploymentPodTemplateAnnotationsMutator,
		reconcilers.DeploymentVolumesMutator,
		reconcilers.DeploymentVolumeMountsMutator,
		reconcilers.DeploymentPortsMutator,
		reconcilers.DeploymentTemplateLabelsMutator,
	)

	deployment := praxisFactory.Deployment()
	err = r.ReconcileResource(ctx, &appsv1.Deployment{}, deployment, reconcilers.DeploymentMutator(deploymentMutators...))
	if err != nil {
		return reconcile.Result{}, err
	}

	//
	// Gateway service
	//
	serviceMutators := []reconcilers.ServiceMutateFn{
		reconcilers.ServicePortMutator,
		reconcilers.ServiceSelectorMutator,
	}

	service := praxisFactory.Service()
	err = r.ReconcileResource(ctx, &v1.Service{}, service, reconcilers.ServiceMutator(serviceMutators...))
	if err != nil {
		return reconcile.Result{}, err
	}

	//
	// Gateway ingress
	//
	ingress := praxisFactory.Ingress()
	err = r.reconcileIngress(ctx, ingress)
	if err != nil {
		return reconcile.Result{}, err
	}

	// Prepare HPA object
	hpaDesired := reconcilers.HpaCR(r.PraxisCR)

	if r.PraxisCR.Spec.Hpa {
		// If HPA is enabled but only the enable field is set, create the initial HPA object and do not reconcile further
		err = r.ReconcileResource(ctx, &hpa.HorizontalPodAutoscaler{}, hpaDesired, reconcilers.HpaCreateOnlyMutator())
		if err != nil {
			return reconcile.Result{}, err
		}
	} else {
		// Check if HPA CR exists, if it does, delete it because HPA is set to false
		k8sutils.TagObjectToDelete(hpaDesired)
		err = r.ReconcileResource(ctx, &hpa.HorizontalPodAutoscaler{}, hpaDesired, reconcilers.HpaDeleteMutator())
		if err != nil {
			return reconcile.Result{}, err
		}
	}

	return reconcile.Result{}, nil
}

func (r *PraxisLogicReconciler) reconcilePraxisCR(ctx context.Context) (ctrl.Result, error) {
	logger, err := logr.FromContext(ctx)
	if err != nil {
		return ctrl.Result{}, err
	}

	changed := false

	tmpChanged := r.PraxisCR.UpdateOperatorVersion()
	changed = changed || tmpChanged

	tmpChanged, err = r.reconcilePraxisSecretLabels(ctx)
	if err != nil {
		return ctrl.Result{}, err
	}
	changed = changed || tmpChanged

	if changed {
		err = r.Client().Update(ctx, r.PraxisCR)
		logger.Info("reconciling", "error", err)
	}

	return ctrl.Result{Requeue: changed}, err
}

func (r *PraxisLogicReconciler) reconcilePraxisSecretLabels(ctx context.Context) (bool, error) {
	secretUIDs, err := r.getSecretUIDs(ctx)
	if err != nil {
		return false, err
	}

	return replacePraxisSecretLabels(r.PraxisCR, secretUIDs), nil
}

func (r *PraxisLogicReconciler) getSecretUIDs(ctx context.Context) ([]string, error) {
	// https certificate secret
	// admin portal secret
	// gateway conf secret
	// custom policy secret(s)
	// custom env secret(s)
	// opentracing tracing config secret (deprecated)
	// opentelemetry tracing config secret

	secretKeys := []client.ObjectKey{}
	if r.PraxisCR.Spec.EmbeddedConfigurationSecretRef != nil {
		secretKeys = append(secretKeys, client.ObjectKey{
			Name:      r.PraxisCR.Spec.EmbeddedConfigurationSecretRef.Name,
			Namespace: r.PraxisCR.Namespace, // review when operator is also cluster scoped
		})
	}

	uids := []string{}
	for idx := range secretKeys {
		secret := &v1.Secret{}
		secretKey := secretKeys[idx]
		err := r.Client().Get(ctx, secretKey, secret)
		r.Logger().V(1).Info("read secret", "objectKey", secretKey, "error", err)
		if err != nil {
			return nil, err
		}
		uids = append(uids, string(secret.GetUID()))
	}

	return uids, nil
}

func (r *PraxisLogicReconciler) reconcileIngress(ctx context.Context, desired *networkingv1.Ingress) error {
	if r.PraxisCR.Spec.ExposedHost == nil {
		k8sutils.TagObjectToDelete(desired)
	}

	return r.ReconcileResource(ctx, &networkingv1.Ingress{}, desired, reconcilers.IngressMutator)
}

func (r *PraxisLogicReconciler) validatePraxisCR(ctx context.Context) error {
	errors := field.ErrorList{}
	// internal validation
	errors = append(errors, r.PraxisCR.Validate()...)

	if len(errors) == 0 {
		return nil
	}

	return errors.ToAggregate()
}
