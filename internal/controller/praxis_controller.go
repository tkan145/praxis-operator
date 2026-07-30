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

package controller

import (
	"context"
	"encoding/json"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/go-logr/logr"
	appsv1alpha1 "github.com/tkan145/praxis-operator/api/v1alpha1"
	"github.com/tkan145/praxis-operator/internal/reconcilers"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	apimachinerymetav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PraxisReconciler reconciles a Praxis object
type PraxisReconciler struct {
	reconcilers.BaseControllerReconciler
	Log                 logr.Logger
	SecretLabelSelector apimachinerymetav1.LabelSelector
	WatchedNamespace    string
}

// blank assignment to verify that ReconcilePraxis implements reconcile.Reconciler
var _ reconcile.Reconciler = &PraxisReconciler{}

// +kubebuilder:rbac:groups=apps.praxis.fast,namespace=placeholder,resources=praxis,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps.praxis.fast,namespace=placeholder,resources=praxis/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apps.praxis.fast,namespace=placeholder,resources=praxis/finalizers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=core,namespace=placeholder,resources=pods;services;services/finalizers;endpoints;persistentvolumeclaims;events;configmaps;secrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps,namespace=placeholder,resources=deployments;daemonsets;replicasets;statefulsets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=monitoring.coreos.com,namespace=placeholder,resources=servicemonitors,verbs=get;create

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the Praxis object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.18.4/pkg/reconcile
func (r *PraxisReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	instance := &appsv1alpha1.Praxis{}
	err := r.Client().Get(ctx, req.NamespacedName, instance)
	if err != nil {
		if errors.IsNotFound(err) {
			logger.Info("Praxis not found")
			return ctrl.Result{}, nil
		}
		logger.Error(err, "Error getting Praxis")
		return ctrl.Result{}, err
	}

	if logger.V(1).Enabled() {
		jsonData, err := json.MarshalIndent(instance, "", "  ")
		if err != nil {
			return ctrl.Result{}, err
		}
		logger.V(1).Info(string(jsonData))
	}

	baseReconciler := reconcilers.NewBaseReconciler(r.Client(), r.APIClientReader(), r.Scheme(), logger)
	logicReconciler := NewPraxisLogicReconciler(baseReconciler, instance)
	specResult, specErr := logicReconciler.Reconcile(ctx)
	if specErr == nil && specResult.Requeue {
		logger.V(1).Info("Reconciling spec not finished. Requeueing.")
		return specResult, nil
	}

	statusResult, statusErr := r.reconcileStatus(ctx, instance, specErr)

	if specErr != nil {
		// Ignore conflicts, resource might just be outdated.
		if errors.IsConflict(specErr) {
			logger.Info("Resource update conflict error. Requeuing...", "error", specErr)
			return ctrl.Result{Requeue: true}, nil
		}

		return ctrl.Result{}, specErr
	}

	if statusErr != nil {
		return ctrl.Result{}, statusErr
	}

	if statusResult.Requeue {
		logger.V(1).Info("Reconciling status not finished. Requeueing.")
		return statusResult, nil
	}

	logger.Info("Successfully reconciled")

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *PraxisReconciler) SetupWithManager(mgr ctrl.Manager) error {
	secretToPraxisEventMapper := &SecretToPraxisEventMapper{
		Context:   context.TODO(),
		K8sClient: r.Client(),
		Logger:    r.Log.WithName("secretToPraxisEventMapper"),
		Namespace: r.WatchedNamespace,
	}

	labelSelectorPredicate, err := predicate.LabelSelectorPredicate(r.SecretLabelSelector)
	if err != nil {
		return nil
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&appsv1alpha1.Praxis{}).
		Watches(
			&corev1.Secret{},
			handler.EnqueueRequestsFromMapFunc(secretToPraxisEventMapper.Map),
			builder.WithPredicates(labelSelectorPredicate),
		).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&networkingv1.Ingress{}).
		Complete(r)
}
