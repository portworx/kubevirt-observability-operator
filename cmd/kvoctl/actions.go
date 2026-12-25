package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"
)

func runActions(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: kvoctl actions <apply|list|enable|disable|delete>")
	}

	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		return err
	}

	if err := batchv1.AddToScheme(scheme); err != nil {
		return err
	}

	if err := actionsv1alpha1.AddToScheme(scheme); err != nil {
		return err
	}

	cfg, err := config.GetConfig()
	if err != nil {
		return fmt.Errorf("load kubeconfig: %w", err)
	}

	k8sClient, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return err
	}

	store := &actions.Store{Client: k8sClient}

	switch args[0] {
	case "list":
		if len(args) != 1 {
			return fmt.Errorf("usage: kvoctl actions list")
		}

		configured, err := store.Get(ctx)
		if err != nil {
			return err
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)

		if _, err := fmt.Fprintln(
			w,
			"NAME\tENABLED\tTYPE\tSCOPE\tCOOLDOWN\tTIMEOUT",
		); err != nil {
			return fmt.Errorf("write actions header: %w", err)
		}

		for _, action := range configured.Actions {
			if _, err := fmt.Fprintf(
				w,
				"%s\t%t\t%s\t%s\t%s\t%s\n",
				action.Name,
				action.Enabled,
				action.Type,
				action.Scope,
				action.Cooldown,
				action.Timeout,
			); err != nil {
				return fmt.Errorf(
					"write action %s: %w",
					action.Name,
					err,
				)
			}
		}

		return w.Flush()

	case "apply":
		fs := flag.NewFlagSet("actions apply", flag.ContinueOnError)
		file := fs.String("f", "", "action configuration file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *file == "" || fs.NArg() != 0 {
			return fmt.Errorf("usage: kvoctl actions apply -f FILE")
		}

		configured, err := actions.LoadConfig(*file)
		if err != nil {
			return err
		}

		if len(configured.Actions) > 0 {
			scheduler := &actionscheduler.Store{
				Client:    k8sClient,
				APIReader: k8sClient,
			}

			if err := scheduler.Initialize(ctx); err != nil {
				return fmt.Errorf(
					"initialize action admission scheduler: %w",
					err,
				)
			}
		}

		for _, action := range configured.Actions {
			if err := store.Apply(ctx, action); err != nil {
				return fmt.Errorf("apply action %s: %w", action.Name, err)
			}
			fmt.Printf("action/%s configured\n", action.Name)
		}
		return nil

	case "enable", "disable", "delete":
		if len(args) != 2 {
			return fmt.Errorf("usage: kvoctl actions %s NAME", args[0])
		}

		name := args[1]
		switch args[0] {
		case "enable":
			err = store.SetEnabled(ctx, name, true)
		case "disable":
			err = store.SetEnabled(ctx, name, false)
		case "delete":
			err = store.Delete(ctx, name)
		}
		if err != nil {
			return err
		}
		fmt.Printf("action/%s %sd\n", name, args[0])
		return nil

	default:
		return fmt.Errorf("unknown actions command %q", args[0])
	}
}
