// Code generated manually until controller-gen is introduced. DO NOT EDIT.

package v1alpha1

func (in *ActionRequest) DeepCopyInto(out *ActionRequest) {
	*out = *in
	in.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	in.Spec.DeepCopyInto(&out.Spec)
	in.Status.DeepCopyInto(&out.Status)
}

func (in *ActionRequest) DeepCopy() *ActionRequest {
	if in == nil {
		return nil
	}

	out := new(ActionRequest)
	in.DeepCopyInto(out)

	return out
}

func (in *ActionRequestList) DeepCopyInto(out *ActionRequestList) {
	*out = *in
	in.ListMeta.DeepCopyInto(&out.ListMeta)

	if in.Items != nil {
		out.Items = make([]ActionRequest, len(in.Items))

		for i := range in.Items {
			in.Items[i].DeepCopyInto(&out.Items[i])
		}
	}
}

func (in *ActionRequestList) DeepCopy() *ActionRequestList {
	if in == nil {
		return nil
	}

	out := new(ActionRequestList)
	in.DeepCopyInto(out)

	return out
}

func (in *ActionRequestSpec) DeepCopyInto(out *ActionRequestSpec) {
	*out = *in
	in.Execution.DeepCopyInto(&out.Execution)
}

func (in *ActionExecutionSpec) DeepCopyInto(out *ActionExecutionSpec) {
	*out = *in

	if in.Job != nil {
		out.Job = new(JobExecutionSpec)
		in.Job.DeepCopyInto(out.Job)
	}

	if in.CRD != nil {
		out.CRD = new(CRDExecutionSpec)
		in.CRD.DeepCopyInto(out.CRD)
	}
}

func (in *JobExecutionSpec) DeepCopyInto(out *JobExecutionSpec) {
	*out = *in

	if in.Command != nil {
		out.Command = append([]string(nil), in.Command...)
	}

	if in.Args != nil {
		out.Args = append([]string(nil), in.Args...)
	}

	if in.Env != nil {
		out.Env = make(map[string]string, len(in.Env))

		for key, value := range in.Env {
			out.Env[key] = value
		}
	}
}

func (in *CRDExecutionSpec) DeepCopyInto(out *CRDExecutionSpec) {
	*out = *in

	in.Template.DeepCopyInto(&out.Template)

	if in.Completion.SuccessValues != nil {
		out.Completion.SuccessValues =
			append([]string(nil), in.Completion.SuccessValues...)
	}

	if in.Completion.FailureValues != nil {
		out.Completion.FailureValues =
			append([]string(nil), in.Completion.FailureValues...)
	}
}

func (in *ActionRequestStatus) DeepCopyInto(out *ActionRequestStatus) {
	*out = *in

	if in.QueuedAt != nil {
		out.QueuedAt = in.QueuedAt.DeepCopy()
	}

	if in.EligibleAfter != nil {
		out.EligibleAfter = in.EligibleAfter.DeepCopy()
	}

	if in.StartedAt != nil {
		out.StartedAt = in.StartedAt.DeepCopy()
	}

	if in.CompletedAt != nil {
		out.CompletedAt = in.CompletedAt.DeepCopy()
	}

	if in.Execution != nil {
		out.Execution = new(ActionExecutionReference)
		*out.Execution = *in.Execution
	}
}
