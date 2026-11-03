package actionscheduler

import (
	"errors"
	"fmt"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestClassifyCreationError(t *testing.T) {
	resource := schema.GroupResource{
		Group:    "portworx.io",
		Resource: "portworxdiags",
	}

	tests := []struct {
		name string
		err  error
		want CreationErrorClass
	}{
		{
			name: "success",
			want: CreationErrorNone,
		},
		{
			name: "forbidden",
			err: apierrors.NewForbidden(
				resource, "diag", errors.New("denied"),
			),
			want: CreationErrorRejected,
		},
		{
			name: "unauthorized",
			err:  apierrors.NewUnauthorized("unauthorized"),
			want: CreationErrorRejected,
		},
		{
			name: "invalid",
			err: apierrors.NewInvalid(
				schema.GroupKind{
					Group: "portworx.io",
					Kind:  "PortworxDiag",
				},
				"diag",
				nil,
			),
			want: CreationErrorRejected,
		},
		{
			name: "bad request",
			err:  apierrors.NewBadRequest("invalid request"),
			want: CreationErrorRejected,
		},
		{
			name: "already exists",
			err:  apierrors.NewAlreadyExists(resource, "diag"),
			want: CreationErrorAmbiguous,
		},
		{
			name: "timeout",
			err:  apierrors.NewTimeoutError("timeout", 5),
			want: CreationErrorAmbiguous,
		},
		{
			name: "server timeout",
			err:  apierrors.NewServerTimeout(resource, "create", 5),
			want: CreationErrorAmbiguous,
		},
		{
			name: "too many requests",
			err:  apierrors.NewTooManyRequests("throttled", 5),
			want: CreationErrorAmbiguous,
		},
		{
			name: "network reset",
			err:  errors.New("connection reset by peer"),
			want: CreationErrorAmbiguous,
		},
		{
			name: "wrapped forbidden",
			err: fmt.Errorf(
				"create diagnostic: %w",
				apierrors.NewForbidden(
					resource, "diag", errors.New("denied"),
				),
			),
			want: CreationErrorRejected,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyCreationError(tt.err)
			if got != tt.want {
				t.Fatalf(
					"expected %q, got %q",
					tt.want, got,
				)
			}
		})
	}
}
