package service

import "context"

type validatedChatIntakeKey struct{}
type admittedChatInputKey struct{}
type admittedTaskInputKey struct{}

// WithValidatedChatIntake is only for the Manager admission transaction after
// authenticating the ordinary chat source and evaluating employee access.
func WithValidatedChatIntake(ctx context.Context) context.Context {
	return context.WithValue(ctx, validatedChatIntakeKey{}, true)
}

func ValidatedChatIntake(ctx context.Context) bool {
	v, _ := ctx.Value(validatedChatIntakeKey{}).(bool)
	return v
}

// WithAdmittedChatInput carries a Manager-issued input reference, not
// authority supplied by the calling model. Resource stores bind it to the
// actual active session/actor before they release a version or credential.
func WithAdmittedChatInput(ctx context.Context, input string) context.Context {
	return context.WithValue(ctx, admittedChatInputKey{}, input)
}

func admittedChatInput(ctx context.Context) string {
	id, _ := ctx.Value(admittedChatInputKey{}).(string)
	return id
}

func WithAdmittedTaskInput(ctx context.Context, input string) context.Context {
	return context.WithValue(ctx, admittedTaskInputKey{}, input)
}

func admittedTaskInput(ctx context.Context) string {
	id, _ := ctx.Value(admittedTaskInputKey{}).(string)
	return id
}

type admittedTaskRuntimeTx interface {
	AuthorizeAdmittedTaskRuntime(context.Context, string, string, string) error
}

type admittedChatRuntimeTx interface {
	AuthorizeAdmittedChatRuntime(context.Context, string, string, string) error
}
