package controller

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-logr/logr"
	appsv1alpha1 "github.com/tkan145/praxis-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	PraxisSecretLabelPrefix = "secret.apps.praxis.fast/"
	PraxisSecretLabelValue  = "true"
)

func praxisSecretLabelKey(uid string) string {
	return fmt.Sprintf("%s%s", PraxisSecretLabelPrefix, uid)
}

func replacePraxisSecretLabels(praxis *appsv1alpha1.Praxis, desiredSecretUIDs []string) bool {
	existingLabels := praxis.GetLabels()

	if existingLabels == nil {
		existingLabels = map[string]string{}
	}

	existingSecretLabels := map[string]string{}

	// existing Secret UIDs not included in desiredAPIUIDs are deleted
	for k := range existingLabels {
		if strings.HasPrefix(k, PraxisSecretLabelPrefix) {
			existingSecretLabels[k] = PraxisSecretLabelValue
			// it is safe to remove keys while looping in range
			delete(existingLabels, k)
		}
	}

	desiredSecretLabels := map[string]string{}
	for _, uid := range desiredSecretUIDs {
		desiredSecretLabels[praxisSecretLabelKey(uid)] = PraxisSecretLabelValue
		existingLabels[praxisSecretLabelKey(uid)] = PraxisSecretLabelValue
	}

	praxis.SetLabels(existingLabels)

	return !reflect.DeepEqual(existingSecretLabels, desiredSecretLabels)
}

// SecretToPraxisEventMapper is an EventHandler that maps secret object to Praxis CR's
type SecretToPraxisEventMapper struct {
	Context   context.Context
	K8sClient client.Client
	Logger    logr.Logger
	Namespace string
}

func (s *SecretToPraxisEventMapper) Map(ctx context.Context, obj client.Object) []reconcile.Request {
	praxisList := &appsv1alpha1.PraxisList{}

	// filter by Secret UID
	opts := []client.ListOption{client.HasLabels{praxisSecretLabelKey(string(obj.GetUID()))}}

	// Support namespace scope or cluster scoped
	if s.Namespace != "" {
		opts = append(opts, client.InNamespace(s.Namespace))
	}

	err := s.K8sClient.List(ctx, praxisList, opts...)
	if err != nil {
		s.Logger.Error(err, "reading Praxis list")
		return nil
	}

	s.Logger.V(1).Info("Processing object", "key", client.ObjectKeyFromObject(obj), "accepted", len(praxisList.Items) > 0)

	requests := []reconcile.Request{}
	for idx := range praxisList.Items {
		requests = append(requests, reconcile.Request{NamespacedName: types.NamespacedName{
			Name:      praxisList.Items[idx].GetName(),
			Namespace: praxisList.Items[idx].GetNamespace(),
		}})
	}

	return requests
}
