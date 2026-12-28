package tailscale

import (
	"context"
	"errors"
	"net/netip"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/ports"
)

type DeviceBinding struct {
	Account    ports.ProviderAccountRef
	Enrollment ports.EnrollmentRef
	NodeID     string
	Name       string
}

type Device struct {
	NodeID    string       `json:"nodeId"`
	Name      string       `json:"name"`
	Tags      []string     `json:"tags"`
	Addresses []netip.Addr `json:"addresses"`
}

func (c *Client) LookupDevice(ctx context.Context, ref ports.EnrollmentRef, binding DeviceBinding) (Device, error) {
	if !c.validDeviceBinding(ref, binding) {
		return Device{}, errcode.PROVIDER001
	}
	token, err := c.exchange(ctx, "devices:core:read")
	if err != nil {
		return Device{}, err
	}
	defer token.Destroy()
	return c.lookupDevice(ctx, token, binding)
}

func (c *Client) DeleteDevice(ctx context.Context, ref ports.EnrollmentRef, binding DeviceBinding) error {
	if !c.validDeviceBinding(ref, binding) {
		return errcode.PROVIDER001
	}
	token, err := c.exchange(ctx, "devices:core")
	if err != nil {
		return err
	}
	defer token.Destroy()
	device, err := c.lookupDevice(ctx, token, binding)
	if err != nil || device.NodeID == "" {
		return err
	}
	err = c.authorized(ctx, token, "DELETE", "/device/"+device.NodeID, nil, nil)
	var failure *Failure
	if err != nil && !isStatus(err, 404) && (!errors.As(err, &failure) || !failure.OutcomeUnknown()) {
		return err
	}
	device, checkErr := c.lookupDevice(ctx, token, binding)
	if checkErr != nil {
		return unconfirmedDelete(checkErr)
	}
	if device.NodeID == "" {
		return nil
	}
	return unconfirmedDelete(err)
}

func (c *Client) validDeviceBinding(ref ports.EnrollmentRef, binding DeviceBinding) bool {
	name, err := validate.DNSName(binding.Name)
	return validEnrollment(ref) && binding.Account == c.scope.Account && binding.Enrollment == ref && identifier(binding.NodeID) && err == nil && name == binding.Name
}

func (c *Client) lookupDevice(ctx context.Context, token secretvalue.Value, binding DeviceBinding) (Device, error) {
	var result struct {
		Devices []Device `json:"devices"`
	}
	path := "/tailnet/" + c.scope.Tailnet + "/devices?fields=all"
	if err := c.authorized(ctx, token, "GET", path, nil, &result); err != nil {
		return Device{}, err
	}
	if result.Devices == nil {
		return Device{}, errcode.PROVIDER002
	}
	var found Device
	for _, device := range result.Devices {
		if !identifier(device.NodeID) {
			return Device{}, errcode.PROVIDER002
		}
		if device.NodeID != binding.NodeID {
			continue
		}
		if found.NodeID != "" || device.Name != binding.Name || !approvedTags(device.Tags) {
			return Device{}, errcode.PROVIDER001
		}
		found = device
	}
	return found, nil
}
