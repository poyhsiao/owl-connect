package runtime

import (
	"net/http"

	"app/services/contract"
)

func (rt *Runtime) validateActionInput(actionID string, input map[string]any) error {
	resolved, err := rt.Catalog.ActionInputContract(actionID)
	if err != nil {
		return err
	}
	if resolved == nil {
		return nil
	}
	if err := resolved.Validate(input); err != nil {
		return &contract.RuntimeError{
			Code:    contract.ErrInvalidInput.Code,
			Status:  http.StatusBadRequest,
			Message: "Action input does not match the action schema.",
			Details: []string{err.Error()},
		}
	}

	return nil
}
