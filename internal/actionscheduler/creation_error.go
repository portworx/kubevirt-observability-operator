package actionscheduler

import (
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// CreationErrorClass describes whether a Kubernetes Create
// response establishes a definite rejection or an uncertain outcome.
type CreationErrorClass string

const (
	CreationErrorNone      CreationErrorClass = "None"
	CreationErrorRejected  CreationErrorClass = "Rejected"
	CreationErrorAmbiguous CreationErrorClass = "Ambiguous"
)

// ClassifyCreationError classifies a Kubernetes API Create result.
//
// Only explicit, non-retryable API rejections are classified
// as rejected. All other errors fail closed as ambiguous.
//
// Classification does not authorize admission release.
func ClassifyCreationError(err error) CreationErrorClass {
	if err == nil {
		return CreationErrorNone
	}

	// AlreadyExists does not establish that the existing
	// resource belongs to this ActionRequest.
	if apierrors.IsAlreadyExists(err) {
		return CreationErrorAmbiguous
	}

	// These API responses explicitly reject the request.
	if apierrors.IsForbidden(err) ||
		apierrors.IsUnauthorized(err) ||
		apierrors.IsInvalid(err) ||
		apierrors.IsBadRequest(err) ||
		apierrors.IsMethodNotSupported(err) ||
		apierrors.IsNotAcceptable(err) ||
		apierrors.IsUnsupportedMediaType(err) {
		return CreationErrorRejected
	}

	// Network errors, timeouts, throttling, server errors,
	// and unrecognized errors have uncertain outcomes.
	return CreationErrorAmbiguous
}
