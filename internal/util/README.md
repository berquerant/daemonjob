# internal/util

Package `util` provides small, reusable internal helper utilities shared across `daemonjob` packages (primarily `internal/controller`).

## Overview

This package isolates general-purpose Go and Kubernetes helpers—generic instantiation and common Kubernetes metadata labels—so controller and reconciler code stays focused on domain logic.

## Package Structure

| File | Key Symbols | Responsibility |
|---|---|---|
| `doc.go` | — | Package-level Go documentation comment. |
| `generic.go` | `EnsureInstance[T]` | Reflection helper that allocates a non-nil pointer value when `T` is a pointer type (used by generic `controller.Get` and `controller.List`). |
| `label.go` | `CommonLabels` | Returns the standard `app.kubernetes.io/name` and `app.kubernetes.io/managed-by` labels applied to managed Kubernetes resources. |
| `util_test.go` | — | Unit tests covering `EnsureInstance` and `CommonLabels`. |
