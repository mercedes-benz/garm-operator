// SPDX-License-Identifier: MIT

package controller

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/cloudbase/garm/client/organizations"
	"github.com/cloudbase/garm/params"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	garmoperatorv1beta1 "github.com/mercedes-benz/garm-operator/api/v1beta1"
	"github.com/mercedes-benz/garm-operator/pkg/annotations"
	garmClient "github.com/mercedes-benz/garm-operator/pkg/client"
	"github.com/mercedes-benz/garm-operator/pkg/client/key"
	"github.com/mercedes-benz/garm-operator/pkg/conditions"
	"github.com/mercedes-benz/garm-operator/pkg/event"
	"github.com/mercedes-benz/garm-operator/pkg/finalizers"
	"github.com/mercedes-benz/garm-operator/pkg/secret"
)

// OrganizationReconciler reconciles a Organization object
type OrganizationReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Recorder events.EventRecorder
}

//+kubebuilder:rbac:groups=core,resources=events,verbs=create;patch
//+kubebuilder:rbac:groups=garm-operator.mercedes-benz.com,namespace=xxxxx,resources=organizations,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=garm-operator.mercedes-benz.com,namespace=xxxxx,resources=organizations/status,verbs=get;update;patch
//+kubebuilder:rbac:groups=garm-operator.mercedes-benz.com,namespace=xxxxx,resources=organizations/finalizers,verbs=update

func (r *OrganizationReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, retErr error) {
	log := log.FromContext(ctx)

	organizationClient := garmClient.NewOrganizationClient()

	organization := &garmoperatorv1beta1.Organization{}
	err := r.Get(ctx, req.NamespacedName, organization)
	if err != nil {
		if apierrors.IsNotFound(err) {
			log.Info("object was not found")
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	initialOrganization := organization.DeepCopy()

	// Ignore objects that are paused
	if annotations.IsPaused(organization) {
		log.Info("Reconciliation is paused for this object")
		return ctrl.Result{}, nil
	}

	// ensure the finalizer
	if finalizerAdded, err := finalizers.EnsureFinalizer(ctx, r.Client, organization, key.OrganizationFinalizerName); err != nil || finalizerAdded {
		return ctrl.Result{}, err
	}

	// Initialize conditions to unknown if not set already
	organization.InitializeConditions()

	// always update the status
	defer func() {
		if !reflect.DeepEqual(organization.Status, initialOrganization.Status) {
			if err := r.Status().Update(ctx, organization); err != nil {
				log.Error(err, "failed to update status")
				res = ctrl.Result{}
				retErr = err
			}
		}
	}()

	// Handle deleted organizations
	if !organization.DeletionTimestamp.IsZero() {
		return r.reconcileDelete(ctx, organizationClient, organization)
	}

	return r.reconcileNormal(ctx, organizationClient, organization)
}

func (r *OrganizationReconciler) reconcileNormal(ctx context.Context, client garmClient.OrganizationClient, organization *garmoperatorv1beta1.Organization) (ctrl.Result, error) {
	log := log.FromContext(ctx)
	log.WithValues("organization", organization.Name)

	webhookSecret, err := secret.FetchRef(ctx, r.Client, &organization.Spec.WebhookSecretRef, organization.Namespace)
	if err != nil {
		event.Error(r.Recorder, organization, "reconcileNormal", err.Error())
		conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.FetchingWebhookSecretRefFailedReason, err.Error())
		conditions.MarkFalse(organization, conditions.WebhookSecretReference, conditions.FetchingWebhookSecretRefFailedReason, err.Error())
		return ctrl.Result{}, err
	}
	conditions.MarkTrue(organization, conditions.WebhookSecretReference, conditions.FetchingWebhookSecretRefSuccessReason, "")

	credentials, err := r.getCredentialsRef(ctx, organization)
	if err != nil {
		event.Error(r.Recorder, organization, "reconcileNormal", err.Error())
		conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.FetchingGithubCredentialsRefFailedReason, err.Error())
		conditions.MarkFalse(organization, conditions.GithubCredentialsReference, conditions.FetchingGithubCredentialsRefFailedReason, err.Error())
		return ctrl.Result{}, err
	}
	conditions.MarkTrue(organization, conditions.GithubCredentialsReference, conditions.FetchingGithubCredentialsRefSuccessReason, "")

	garmOrganization, err := r.getExistingGarmOrg(ctx, client, organization)
	if err != nil {
		event.Error(r.Recorder, organization, "reconcileNormal", err.Error())
		conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.GarmAPIErrorReason, err.Error())
		return ctrl.Result{}, err
	}

	// create organization on garm side if it does not exist
	if reflect.ValueOf(garmOrganization).IsZero() {
		garmOrganization, err = r.createOrganization(ctx, client, organization, webhookSecret)
		if err != nil {
			event.Error(r.Recorder, organization, "reconcileNormal", err.Error())
			conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.GarmAPIErrorReason, err.Error())
			return ctrl.Result{}, err
		}
	}

	// update organization anytime
	garmOrganization, err = r.updateOrganization(ctx, client, garmOrganization.ID, params.UpdateEntityParams{
		CredentialsName:  credentials.Name,
		WebhookSecret:    webhookSecret,
		PoolBalancerType: organization.Spec.PoolBalancerType,
	})
	if err != nil {
		event.Error(r.Recorder, organization, "reconcileNormal", err.Error())
		conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.GarmAPIErrorReason, err.Error())
		return ctrl.Result{}, err
	}

	// set and update organization status
	organization.Status.ID = garmOrganization.ID
	conditions.MarkTrue(organization, conditions.ReadyCondition, conditions.SuccessfulReconcileReason, "")
	conditions.MarkTrue(organization, conditions.PoolManager, conditions.PoolManagerRunningReason, "")

	if !garmOrganization.PoolManagerStatus.IsRunning {
		conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.PoolManagerFailureReason, "Pool Manager is not running")
		conditions.MarkFalse(organization, conditions.PoolManager, conditions.PoolManagerFailureReason, garmOrganization.PoolManagerStatus.FailureReason)
	}

	log.Info("reconciling organization successfully done")

	return ctrl.Result{}, nil
}

func (r *OrganizationReconciler) createOrganization(ctx context.Context, client garmClient.OrganizationClient, organization *garmoperatorv1beta1.Organization, webhookSecret string) (params.Organization, error) {
	log := log.FromContext(ctx)
	log.WithValues("organization", organization.Name)

	log.Info("Organization doesn't exist on garm side. Creating new organization in garm.")
	event.Creating(r.Recorder, organization, "createOrganization", "organization doesn't exist on garm side")

	retValue, err := client.CreateOrganization(
		organizations.NewCreateOrgParams().
			WithBody(params.CreateOrgParams{
				Name:             organization.Name,
				CredentialsName:  organization.GetCredentialsName(),
				WebhookSecret:    webhookSecret, // gh hook secret
				PoolBalancerType: organization.Spec.PoolBalancerType,
			}))
	if err != nil {
		log.V(1).Info(fmt.Sprintf("client.CreateOrganization error: %s", err))
		return params.Organization{}, err
	}

	log.V(1).Info(fmt.Sprintf("organization %s created - return Value %v", organization.Name, retValue))

	log.Info("creating organization in garm succeeded")
	event.Info(r.Recorder, organization, "createOrganization", "creating organization in garm succeeded")

	return retValue.Payload, nil
}

func (r *OrganizationReconciler) updateOrganization(ctx context.Context, client garmClient.OrganizationClient, statusID string, updateParams params.UpdateEntityParams) (params.Organization, error) {
	log := log.FromContext(ctx)
	log.V(1).Info("update credentials and webhook secret in garm organization")

	// update credentials and webhook secret
	retValue, err := client.UpdateOrganization(
		organizations.NewUpdateOrgParams().
			WithOrgID(statusID).
			WithBody(updateParams))
	if err != nil {
		log.V(1).Info(fmt.Sprintf("client.UpdateOrganization error: %s", err))
		return params.Organization{}, err
	}

	return retValue.Payload, nil
}

func (r *OrganizationReconciler) getExistingGarmOrg(ctx context.Context, client garmClient.OrganizationClient, organization *garmoperatorv1beta1.Organization) (params.Organization, error) {
	log := log.FromContext(ctx)
	log.WithValues("organization", organization.Name)

	log.Info("checking if organization already exists on garm side")
	organizations, err := client.ListOrganizations(organizations.NewListOrgsParams())
	if err != nil {
		return params.Organization{}, fmt.Errorf("getExistingGarmOrg: %w", err)
	}

	log.Info(fmt.Sprintf("%d organizations discovered", len(organizations.Payload)))
	log.V(1).Info(fmt.Sprintf("organizations on garm side: %#v", organizations.Payload))

	for _, garmOrganization := range organizations.Payload {
		if strings.EqualFold(garmOrganization.Name, organization.Name) {
			return garmOrganization, nil
		}
	}
	return params.Organization{}, nil
}

// existsInGarm checks if garm still knows an organization with the ID from the status
func (r *OrganizationReconciler) existsInGarm(client garmClient.OrganizationClient, organization *garmoperatorv1beta1.Organization) (bool, error) {
	result, err := client.ListOrganizations(organizations.NewListOrgsParams())
	if err != nil {
		return false, err
	}

	for _, garmOrganization := range result.Payload {
		if garmOrganization.ID == organization.Status.ID {
			return true, nil
		}
	}
	return false, nil
}

func (r *OrganizationReconciler) reconcileDelete(ctx context.Context, client garmClient.OrganizationClient, organization *garmoperatorv1beta1.Organization) (ctrl.Result, error) {
	log := log.FromContext(ctx)
	log.WithValues("organization", organization.Name)

	log.Info("starting organization deletion")
	event.Deleting(r.Recorder, organization, "reconcileDelete", "starting organization deletion")
	conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.DeletingReason, conditions.DeletingOrgMsg)

	err := client.DeleteOrganization(
		organizations.NewDeleteOrgParams().
			WithOrgID(organization.Status.ID),
	)
	// garm also returns a 404 if the organization exists but its pool manager isn't loaded,
	// so the organization only counts as deleted if garm doesn't list it anymore
	if garmClient.IsNotFoundError(err) {
		exists, listErr := r.existsInGarm(client, organization)
		if listErr != nil {
			err = listErr
		} else if !exists {
			err = nil
		}
	}
	if err != nil {
		log.V(1).Info(fmt.Sprintf("client.DeleteOrganization error: %s", err))
		event.Error(r.Recorder, organization, "reconcileDelete", err.Error())
		conditions.MarkFalse(organization, conditions.ReadyCondition, conditions.GarmAPIErrorReason, err.Error())
		return ctrl.Result{}, err
	}

	if controllerutil.ContainsFinalizer(organization, key.OrganizationFinalizerName) {
		controllerutil.RemoveFinalizer(organization, key.OrganizationFinalizerName)

		// update immediately
		if err := r.Update(ctx, organization); err != nil {
			return ctrl.Result{}, err
		}
	}

	log.Info("organization deletion done")

	return ctrl.Result{}, nil
}

func (r *OrganizationReconciler) getCredentialsRef(ctx context.Context, org *garmoperatorv1beta1.Organization) (*garmoperatorv1beta1.GitHubCredential, error) {
	creds := &garmoperatorv1beta1.GitHubCredential{}
	err := r.Get(ctx, types.NamespacedName{
		Namespace: org.Namespace,
		Name:      org.Spec.CredentialsRef.Name,
	}, creds)
	if err != nil {
		return creds, err
	}
	return creds, nil
}

func (r *OrganizationReconciler) findOrgsForCredentials(ctx context.Context, obj client.Object) []reconcile.Request {
	credentials, ok := obj.(*garmoperatorv1beta1.GitHubCredential)
	if !ok {
		return nil
	}

	var orgs garmoperatorv1beta1.OrganizationList
	if err := r.List(ctx, &orgs); err != nil {
		return nil
	}

	var requests []reconcile.Request
	for _, org := range orgs.Items {
		if org.GetCredentialsName() == credentials.Name {
			requests = append(requests, reconcile.Request{
				NamespacedName: types.NamespacedName{
					Namespace: org.Namespace,
					Name:      org.Name,
				},
			})
		}
	}

	return requests
}

// SetupWithManager sets up the controller with the Manager.
func (r *OrganizationReconciler) SetupWithManager(mgr ctrl.Manager, options controller.Options) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&garmoperatorv1beta1.Organization{}).
		Watches(
			&garmoperatorv1beta1.GitHubCredential{},
			handler.EnqueueRequestsFromMapFunc(r.findOrgsForCredentials),
			builder.WithPredicates(predicate.ResourceVersionChangedPredicate{}),
		).
		WithOptions(options).
		Complete(r)
}
