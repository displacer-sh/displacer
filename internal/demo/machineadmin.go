package demo

import (
	"context"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/wire"
)

// machineAdmin is adding and removing machines, which the worlds have.
// The Add a machine sheet shows its six words and "added", and nothing
// changes.
type machineAdmin interface {
	OfferMachine(ctx context.Context, name, addr, code string) (wire.EnrollOffer, error)
	ConfirmMachine(ctx context.Context, name string, tags []string) (device.MachineInfo, error)
	CancelMachine(name string)
	RemoveMachine(ctx context.Context, name string) error
	UpdateMachine(ctx context.Context, machine string, in daemon.MachineUpdateRequest) (daemon.MachineUpdate, error)
	UpdateHub(ctx context.Context, in daemon.MachineUpdateRequest) (daemon.MachineUpdate, error)
}

// admin is the world's machineAdmin, or nil if it has none.
func (b *Backend) admin() machineAdmin {
	if a, ok := b.World.(machineAdmin); ok {
		return a
	}
	return nil
}

// OfferMachine is the world's offer: the same six words for any code.
func (b *Backend) OfferMachine(ctx context.Context, name, addr, code string) (wire.EnrollOffer, error) {
	if a := b.admin(); a != nil {
		return a.OfferMachine(ctx, name, addr, code)
	}
	return wire.EnrollOffer{}, errDemo
}

// ConfirmMachine says the machine was added; nothing is.
func (b *Backend) ConfirmMachine(ctx context.Context, name string, tags []string) (device.MachineInfo, error) {
	if a := b.admin(); a != nil {
		return a.ConfirmMachine(ctx, name, tags)
	}
	return device.MachineInfo{}, errDemo
}

// CancelMachine does nothing.
func (b *Backend) CancelMachine(name string) {
	if a := b.admin(); a != nil {
		a.CancelMachine(name)
	}
}

// RemoveMachine changes nothing.
func (b *Backend) RemoveMachine(ctx context.Context, name string) error {
	if a := b.admin(); a != nil {
		return a.RemoveMachine(ctx, name)
	}
	return errDemo
}

// UpdateHub says what the hub's update would do, or that it was done;
// nothing changes.
func (b *Backend) UpdateHub(ctx context.Context, in daemon.MachineUpdateRequest) (daemon.MachineUpdate, error) {
	if a := b.admin(); a != nil {
		return a.UpdateHub(ctx, in)
	}
	return daemon.MachineUpdate{}, errDemo
}

// UpdateMachine says what an update would do, or that it was done;
// nothing changes.
func (b *Backend) UpdateMachine(ctx context.Context, machine string, in daemon.MachineUpdateRequest) (daemon.MachineUpdate, error) {
	if a := b.admin(); a != nil {
		return a.UpdateMachine(ctx, machine, in)
	}
	return daemon.MachineUpdate{}, errDemo
}
