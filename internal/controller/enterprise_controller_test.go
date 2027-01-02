// SPDX-License-Identifier: MIT

package controller

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/cloudbase/garm/client/enterprises"
	"github.com/cloudbase/garm/params"
	"go.uber.org/mock/gomock"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	garmoperatorv1beta1 "github.com/mercedes-benz/garm-operator/api/v1beta1"
	"github.com/mercedes-benz/garm-operator/pkg/client/key"
	"github.com/mercedes-benz/garm-operator/pkg/client/mock"
	"github.com/mercedes-benz/garm-operator/pkg/conditions"
)

func TestEnterpriseReconciler_reconcileNormal(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	defer mockCtrl.Finish()

	tests := []struct {
		name              string
		object            runtime.Object
		expectGarmRequest func(m *mock.MockEnterpriseClientMockRecorder)
		runtimeObjects    []runtime.Object
		wantErr           bool
		expectedObject    *garmoperatorv1beta1.Enterprise
	}{
		{
			name: "enterprise exist - update",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
				},
			},
			runtimeObjects: []runtime.Object{
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "default",
						Name:      "my-webhook-secret",
					},
					Data: map[string][]byte{
						"webhookSecret": []byte("foobar"),
					},
				},
				&garmoperatorv1beta1.GitHubCredential{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "github-creds",
						Namespace: "default",
					},
					Spec: garmoperatorv1beta1.GitHubCredentialSpec{
						Description: "github-creds",
						EndpointRef: corev1.TypedLocalObjectReference{},
						AuthType:    "pat",
						SecretRef: garmoperatorv1beta1.SecretRef{
							Name: "github-secret",
							Key:  "token",
						},
					},
				},
			},
			expectedObject: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
					Conditions: []metav1.Condition{
						{
							Type:               string(conditions.ReadyCondition),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "Pool Manager is not running",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.GithubCredentialsReference),
							Reason:             string(conditions.FetchingGithubCredentialsRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.PoolManager),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.WebhookSecretReference),
							Reason:             string(conditions.FetchingWebhookSecretRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
					},
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				m.ListEnterprises(enterprises.NewListEnterprisesParams()).Return(&enterprises.ListEnterprisesOK{Payload: params.Enterprises{
					//nolint:gosec
					{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}}, nil)
				m.UpdateEnterprise(enterprises.NewUpdateEnterpriseParams().
					WithEnterpriseID("e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e").
					//nolint:gosec
					WithBody(params.UpdateEntityParams{
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					})).Return(&enterprises.UpdateEnterpriseOK{
					//nolint:gosec
					Payload: params.Enterprise{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}, nil)
			},
		},
		{
			name: "enterprise exist but spec has changed - update",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "has-changed",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
				},
			},
			runtimeObjects: []runtime.Object{
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "default",
						Name:      "my-webhook-secret",
					},
					Data: map[string][]byte{
						"webhookSecret": []byte("has-changed"),
					},
				},
				&garmoperatorv1beta1.GitHubCredential{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "has-changed",
						Namespace: "default",
					},
					Spec: garmoperatorv1beta1.GitHubCredentialSpec{
						Description: "github-creds",
						EndpointRef: corev1.TypedLocalObjectReference{},
						AuthType:    "pat",
						SecretRef: garmoperatorv1beta1.SecretRef{
							Name: "github-secret",
							Key:  "token",
						},
					},
				},
			},
			expectedObject: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "has-changed",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
					Conditions: []metav1.Condition{
						{
							Type:               string(conditions.ReadyCondition),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "Pool Manager is not running",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.GithubCredentialsReference),
							Reason:             string(conditions.FetchingGithubCredentialsRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.PoolManager),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.WebhookSecretReference),
							Status:             metav1.ConditionTrue,
							Message:            "",
							Reason:             string(conditions.FetchingWebhookSecretRefSuccessReason),
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
					},
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				m.ListEnterprises(enterprises.NewListEnterprisesParams()).Return(&enterprises.ListEnterprisesOK{Payload: params.Enterprises{
					//nolint:gosec
					{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}}, nil)
				m.UpdateEnterprise(enterprises.NewUpdateEnterpriseParams().
					WithEnterpriseID("e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e").
					WithBody(params.UpdateEntityParams{
						CredentialsName: "has-changed",
						WebhookSecret:   "has-changed",
					})).Return(&enterprises.UpdateEnterpriseOK{
					Payload: params.Enterprise{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
						Name:            "existing-enterprise",
						CredentialsName: "has-changed",
						WebhookSecret:   "has-changed",
					},
				}, nil)
			},
		},
		{
			name: "enterprise exist but pool status has changed - update",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
				},
			},
			expectedObject: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
					Conditions: []metav1.Condition{
						{
							Type:               string(conditions.ReadyCondition),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "Pool Manager is not running",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.GithubCredentialsReference),
							Reason:             string(conditions.FetchingGithubCredentialsRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.PoolManager),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "no resources available",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.WebhookSecretReference),
							Status:             metav1.ConditionTrue,
							Message:            "",
							Reason:             string(conditions.FetchingWebhookSecretRefSuccessReason),
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
					},
				},
			},
			runtimeObjects: []runtime.Object{
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "default",
						Name:      "my-webhook-secret",
					},
					Data: map[string][]byte{
						"webhookSecret": []byte("foobar"),
					},
				},
				&garmoperatorv1beta1.GitHubCredential{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "github-creds",
						Namespace: "default",
					},
					Spec: garmoperatorv1beta1.GitHubCredentialSpec{
						Description: "github-creds",
						EndpointRef: corev1.TypedLocalObjectReference{},
						AuthType:    "pat",
						SecretRef: garmoperatorv1beta1.SecretRef{
							Name: "github-secret",
							Key:  "token",
						},
					},
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				m.ListEnterprises(enterprises.NewListEnterprisesParams()).Return(&enterprises.ListEnterprisesOK{Payload: params.Enterprises{
					//nolint:gosec
					{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}}, nil)
				m.UpdateEnterprise(enterprises.NewUpdateEnterpriseParams().
					WithEnterpriseID("e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e").
					//nolint:gosec
					WithBody(params.UpdateEntityParams{
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					})).Return(&enterprises.UpdateEnterpriseOK{
					//nolint:gosec
					Payload: params.Enterprise{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
						PoolManagerStatus: params.PoolManagerStatus{
							IsRunning:     false,
							FailureReason: "no resources available",
						},
					},
				}, nil)
			},
		},
		{
			name: "enterprise does not exist - create and update",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "new-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
			},
			expectedObject: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "new-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "9e0da3cb-130b-428d-aa8a-e314d955060e",
					Conditions: []metav1.Condition{
						{
							Type:               string(conditions.ReadyCondition),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "Pool Manager is not running",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.GithubCredentialsReference),
							Reason:             string(conditions.FetchingGithubCredentialsRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.PoolManager),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.WebhookSecretReference),
							Status:             metav1.ConditionTrue,
							Message:            "",
							Reason:             string(conditions.FetchingWebhookSecretRefSuccessReason),
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
					},
				},
			},
			runtimeObjects: []runtime.Object{
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "default",
						Name:      "my-webhook-secret",
					},
					Data: map[string][]byte{
						"webhookSecret": []byte("foobar"),
					},
				},
				&garmoperatorv1beta1.GitHubCredential{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "github-creds",
						Namespace: "default",
					},
					Spec: garmoperatorv1beta1.GitHubCredentialSpec{
						Description: "github-creds",
						EndpointRef: corev1.TypedLocalObjectReference{},
						AuthType:    "pat",
						SecretRef: garmoperatorv1beta1.SecretRef{
							Name: "github-secret",
							Key:  "token",
						},
					},
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				//nolint:gosec
				m.ListEnterprises(enterprises.NewListEnterprisesParams()).Return(&enterprises.ListEnterprisesOK{Payload: params.Enterprises{
					{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}}, nil)
				m.CreateEnterprise(enterprises.NewCreateEnterpriseParams().WithBody(
					//nolint:gosec
					params.CreateEnterpriseParams{
						Name:            "new-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					})).Return(&enterprises.CreateEnterpriseOK{
					//nolint:gosec
					Payload: params.Enterprise{
						ID:              "9e0da3cb-130b-428d-aa8a-e314d955060e",
						Name:            "new-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}, nil)
				m.UpdateEnterprise(enterprises.NewUpdateEnterpriseParams().
					WithEnterpriseID("9e0da3cb-130b-428d-aa8a-e314d955060e").
					//nolint:gosec
					WithBody(params.UpdateEntityParams{
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					})).Return(&enterprises.UpdateEnterpriseOK{
					//nolint:gosec
					Payload: params.Enterprise{
						ID:              "9e0da3cb-130b-428d-aa8a-e314d955060e",
						Name:            "new-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}, nil)
			},
		},
		{
			name: "enterprise already exist in garm - update",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "new-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
			},
			expectedObject: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "new-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-12345",
					Conditions: []metav1.Condition{
						{
							Type:               string(conditions.ReadyCondition),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "Pool Manager is not running",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.GithubCredentialsReference),
							Reason:             string(conditions.FetchingGithubCredentialsRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.PoolManager),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.WebhookSecretReference),
							Status:             metav1.ConditionTrue,
							Message:            "",
							Reason:             string(conditions.FetchingWebhookSecretRefSuccessReason),
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
					},
				},
			},
			runtimeObjects: []runtime.Object{
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "default",
						Name:      "my-webhook-secret",
					},
					Data: map[string][]byte{
						"webhookSecret": []byte("foobar"),
					},
				},
				&garmoperatorv1beta1.GitHubCredential{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "github-creds",
						Namespace: "default",
					},
					Spec: garmoperatorv1beta1.GitHubCredentialSpec{
						Description: "github-creds",
						EndpointRef: corev1.TypedLocalObjectReference{},
						AuthType:    "pat",
						SecretRef: garmoperatorv1beta1.SecretRef{
							Name: "github-secret",
							Key:  "token",
						},
					},
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				m.ListEnterprises(enterprises.NewListEnterprisesParams()).Return(&enterprises.ListEnterprisesOK{Payload: params.Enterprises{
					{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-12345",
						Name:            "new-enterprise",
						CredentialsName: "totally-insecure",
					},
				}}, nil)
				m.UpdateEnterprise(enterprises.NewUpdateEnterpriseParams().
					WithEnterpriseID("e1dbf9a6-a9f6-4594-a5ac-12345").
					//nolint:gosec
					WithBody(params.UpdateEntityParams{
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					})).Return(&enterprises.UpdateEnterpriseOK{
					//nolint:gosec
					Payload: params.Enterprise{
						ID:              "e1dbf9a6-a9f6-4594-a5ac-12345",
						Name:            "new-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}, nil)
			},
		},
		{
			name: "enterprise does not exist in garm - create update",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-ae78a8f27a3e",
				},
			},
			runtimeObjects: []runtime.Object{
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "default",
						Name:      "my-webhook-secret",
					},
					Data: map[string][]byte{
						"webhookSecret": []byte("foobar"),
					},
				},
				&garmoperatorv1beta1.GitHubCredential{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "github-creds",
						Namespace: "default",
					},
					Spec: garmoperatorv1beta1.GitHubCredentialSpec{
						Description: "github-creds",
						EndpointRef: corev1.TypedLocalObjectReference{},
						AuthType:    "pat",
						SecretRef: garmoperatorv1beta1.SecretRef{
							Name: "github-secret",
							Key:  "token",
						},
					},
				},
			},
			expectedObject: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "existing-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "9e0da3cb-130b-428d-aa8a-e314d955060e",
					Conditions: []metav1.Condition{
						{
							Type:               string(conditions.ReadyCondition),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "Pool Manager is not running",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.GithubCredentialsReference),
							Reason:             string(conditions.FetchingGithubCredentialsRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.PoolManager),
							Reason:             string(conditions.PoolManagerFailureReason),
							Status:             metav1.ConditionFalse,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.WebhookSecretReference),
							Reason:             string(conditions.FetchingWebhookSecretRefSuccessReason),
							Status:             metav1.ConditionTrue,
							Message:            "",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
					},
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				m.ListEnterprises(enterprises.NewListEnterprisesParams()).Return(&enterprises.ListEnterprisesOK{Payload: params.Enterprises{
					{},
				}}, nil)
				m.CreateEnterprise(enterprises.NewCreateEnterpriseParams().WithBody(
					//nolint:gosec
					params.CreateEnterpriseParams{
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					})).Return(&enterprises.CreateEnterpriseOK{
					//nolint:gosec
					Payload: params.Enterprise{
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
						ID:              "9e0da3cb-130b-428d-aa8a-e314d955060e",
					},
				}, nil)
				m.UpdateEnterprise(enterprises.NewUpdateEnterpriseParams().
					WithEnterpriseID("9e0da3cb-130b-428d-aa8a-e314d955060e").
					//nolint:gosec
					WithBody(params.UpdateEntityParams{
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					})).Return(&enterprises.UpdateEnterpriseOK{
					//nolint:gosec
					Payload: params.Enterprise{
						ID:              "9e0da3cb-130b-428d-aa8a-e314d955060e",
						Name:            "existing-enterprise",
						CredentialsName: "github-creds",
						WebhookSecret:   "foobar",
					},
				}, nil)
			},
		},
		{
			name: "secret ref not found condition",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "new-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{},
			},
			runtimeObjects: []runtime.Object{},
			expectedObject: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "new-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(conditions.ReadyCondition),
							Reason:             string(conditions.FetchingWebhookSecretRefFailedReason),
							Status:             metav1.ConditionFalse,
							Message:            "secrets \"my-webhook-secret\" not found",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.GithubCredentialsReference),
							Reason:             string(conditions.UnknownReason),
							Status:             metav1.ConditionUnknown,
							Message:            conditions.CredentialsNotReconciledYetMsg,
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.PoolManager),
							Reason:             string(conditions.UnknownReason),
							Status:             metav1.ConditionUnknown,
							Message:            conditions.GarmServerNotReconciledYetMsg,
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
						{
							Type:               string(conditions.WebhookSecretReference),
							Reason:             string(conditions.FetchingWebhookSecretRefFailedReason),
							Status:             metav1.ConditionFalse,
							Message:            "secrets \"my-webhook-secret\" not found",
							LastTransitionTime: metav1.NewTime(time.Now()),
						},
					},
				},
			},
			expectGarmRequest: func(_ *mock.MockEnterpriseClientMockRecorder) {},
			wantErr:           true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schemeBuilder := runtime.SchemeBuilder{
				garmoperatorv1beta1.AddToScheme,
			}

			err := schemeBuilder.AddToScheme(scheme.Scheme)
			if err != nil {
				t.Fatal(err)
			}
			runtimeObjects := []runtime.Object{tt.object}
			runtimeObjects = append(runtimeObjects, tt.runtimeObjects...)
			client := fake.NewClientBuilder().WithScheme(scheme.Scheme).WithRuntimeObjects(runtimeObjects...).WithStatusSubresource(&garmoperatorv1beta1.Enterprise{}).Build()

			// create a fake reconciler
			reconciler := &EnterpriseReconciler{
				Client:   client,
				Recorder: events.NewFakeRecorder(3),
			}

			enterprise := tt.object.DeepCopyObject().(*garmoperatorv1beta1.Enterprise)

			mockEnterpriseClient := mock.NewMockEnterpriseClient(mockCtrl)
			tt.expectGarmRequest(mockEnterpriseClient.EXPECT())

			enterprise.InitializeConditions()

			_, err = reconciler.reconcileNormal(context.Background(), mockEnterpriseClient, enterprise)
			if (err != nil) != tt.wantErr {
				t.Errorf("EnterpriseReconciler.reconcileNormal() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			// clear out annotations to avoid comparison errors
			enterprise.Annotations = nil

			// empty resource version to avoid comparison errors
			enterprise.ResourceVersion = ""

			// clear conditions lastTransitionTime to avoid comparison errors
			conditions.NilLastTransitionTime(tt.expectedObject)
			conditions.NilLastTransitionTime(enterprise)

			if !reflect.DeepEqual(enterprise, tt.expectedObject) {
				t.Errorf("EnterpriseReconciler.reconcileNormal() \ngot = %#v\n want %#v", enterprise, tt.expectedObject)
			}
		})
	}
}

func TestEnterpriseReconciler_reconcileDelete(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	defer mockCtrl.Finish()

	tests := []struct {
		name              string
		object            runtime.Object
		runtimeObjects    []runtime.Object
		expectGarmRequest func(m *mock.MockEnterpriseClientMockRecorder)
		wantErr           bool
		expectedObject    *garmoperatorv1beta1.Enterprise
	}{
		{
			name: "delete enterprise",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "delete-enterprise",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Spec: garmoperatorv1beta1.EnterpriseSpec{
					CredentialsRef: corev1.TypedLocalObjectReference{
						APIGroup: &garmoperatorv1beta1.GroupVersion.Group,
						Kind:     "GitHubCredential",
						Name:     "github-creds",
					},
					WebhookSecretRef: garmoperatorv1beta1.SecretRef{
						Name: "my-webhook-secret",
						Key:  "webhookSecret",
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-12345",
				},
			},
			runtimeObjects: []runtime.Object{
				&corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "default",
						Name:      "my-webhook-secret",
					},
					Data: map[string][]byte{
						"webhookSecret": []byte("foobar"),
					},
				},
				&garmoperatorv1beta1.GitHubCredential{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "github-creds",
						Namespace: "default",
					},
					Spec: garmoperatorv1beta1.GitHubCredentialSpec{
						Description: "github-creds",
						EndpointRef: corev1.TypedLocalObjectReference{},
						AuthType:    "pat",
						SecretRef: garmoperatorv1beta1.SecretRef{
							Name: "github-secret",
							Key:  "token",
						},
					},
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				m.DeleteEnterprise(
					enterprises.NewDeleteEnterpriseParams().
						WithEnterpriseID("e1dbf9a6-a9f6-4594-a5ac-12345"),
				).Return(nil)
			},
		},
		{
			name: "delete enterprise which is already gone in garm",
			object: &garmoperatorv1beta1.Enterprise{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "missing-in-garm",
					Namespace: "default",
					Finalizers: []string{
						key.EnterpriseFinalizerName,
					},
				},
				Status: garmoperatorv1beta1.EnterpriseStatus{
					ID: "e1dbf9a6-a9f6-4594-a5ac-12345",
				},
			},
			expectGarmRequest: func(m *mock.MockEnterpriseClientMockRecorder) {
				m.DeleteEnterprise(
					enterprises.NewDeleteEnterpriseParams().
						WithEnterpriseID("e1dbf9a6-a9f6-4594-a5ac-12345"),
				).Return(enterprises.NewDeleteEnterpriseDefault(404))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schemeBuilder := runtime.SchemeBuilder{
				garmoperatorv1beta1.AddToScheme,
			}

			err := schemeBuilder.AddToScheme(scheme.Scheme)
			if err != nil {
				t.Fatal(err)
			}

			runtimeObjects := []runtime.Object{tt.object}
			runtimeObjects = append(runtimeObjects, tt.runtimeObjects...)
			client := fake.NewClientBuilder().WithScheme(scheme.Scheme).WithRuntimeObjects(runtimeObjects...).WithStatusSubresource(&garmoperatorv1beta1.Enterprise{}).Build()

			// create a fake reconciler
			reconciler := &EnterpriseReconciler{
				Client:   client,
				Recorder: events.NewFakeRecorder(3),
			}

			enterprise := tt.object.DeepCopyObject().(*garmoperatorv1beta1.Enterprise)

			mockEnterpriseClient := mock.NewMockEnterpriseClient(mockCtrl)
			tt.expectGarmRequest(mockEnterpriseClient.EXPECT())

			_, err = reconciler.reconcileDelete(context.Background(), mockEnterpriseClient, enterprise)
			if (err != nil) != tt.wantErr {
				t.Errorf("EnterpriseReconciler.reconcileDelete() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			// check for mandatory finalizer
			if controllerutil.ContainsFinalizer(enterprise, key.EnterpriseFinalizerName) {
				t.Errorf("EnterpriseReconciler.Reconcile() finalizer still exist")
				return
			}
		})
	}
}
