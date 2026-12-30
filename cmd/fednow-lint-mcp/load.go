package main

import "github.com/piovani/fednow-lint-mcp/internal/validator"

func load(dir string) (validator.Validator, error) {
	engine, err := validator.LoadWithBundled(dir)
	if err != nil {
		return nil, err // avoid returning a typed nil inside the interface
	}
	return engine, nil
}
