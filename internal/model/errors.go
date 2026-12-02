package model

import "errors"

var (
	ErrLoginTaken          = errors.New("login is already taken")
	ErrInvalidCredentials  = errors.New("invalid login or password")
	ErrCredentialsFormat   = errors.New("login or password is empty or too long")
	ErrUserNotFound        = errors.New("user not found")
	ErrOrderOwnedByUser    = errors.New("order is already uploaded by this user")
	ErrOrderOwnedByAnother = errors.New("order is already uploaded by another user")
	ErrInvalidOrderNumber  = errors.New("invalid order number")
	ErrInsufficientFunds   = errors.New("insufficient funds")
	ErrWithdrawalExists    = errors.New("withdrawal for this order already exists")
	ErrWithdrawalFormat    = errors.New("withdrawal order is empty or sum is not positive")
)
