"""Experimental Neutron-side quota contract, not an installed ML2 driver.

Keystone auth, DB transactions, revision compare-and-swap, migration, and
actual OVN convergence must be wired by a reviewed Neutron extension.
No shell, network, database, or NB write paths exist in this reference.
"""
from dataclasses import dataclass
from uuid import UUID

FIELD = "ovn_ct_zone_limit"
OPTION = "ct-zone-limit"
UINT32_MAX = (1 << 32) - 1

class ContractError(ValueError):
    pass

def positive_quota(value):
    if type(value) is not int or not 1 <= value <= UINT32_MAX:
        raise ContractError("quota must be a positive uint32")
    return value

@dataclass(frozen=True)
class Enrollment:
    # Server-owned record, never derive values from a caller-supplied body.
    principal_id: str
    project_id: str
    port_id: str
    max_limit: int

def authorize_change(authenticated_principal, enrolled, current, expected_revision, body):
    """Validate one proposed change; caller must hold authoritative DB CAS.

    authenticated_principal must be identity from trusted Keystone middleware.
    This function alone does not authenticate anything or persist a change.
    """
    if not isinstance(enrolled, Enrollment) or not enrolled.principal_id or not enrolled.project_id:
        raise ContractError("missing server enrollment")
    try:
        if str(UUID(enrolled.port_id)) != enrolled.port_id:
            raise ContractError("invalid enrolled port UUID")
    except (TypeError, AttributeError, ValueError) as exc:
        raise ContractError("invalid enrolled port UUID") from exc
    if authenticated_principal != enrolled.principal_id:
        raise ContractError("principal not enrolled")
    if current.get("id") != enrolled.port_id or current.get("project_id") != enrolled.project_id:
        raise ContractError("port not enrolled")
    if type(expected_revision) is not int or expected_revision < 0 or type(current.get("revision_number")) is not int or current["revision_number"] != expected_revision:
        raise ContractError("revision mismatch")
    if (current.get("status") != "ACTIVE" or not current.get("binding:host_id")
            or current.get("binding:vif_type") != "ovs"
            or current.get("binding:vnic_type") != "normal"
            or current.get("binding:profile") != {}
            or not str(current.get("device_owner", "")).startswith("compute:")):
        raise ContractError("port is not a stable compute VIF")
    if type(body) is not dict or set(body) != {"port"} or type(body["port"]) is not dict or set(body["port"]) != {FIELD}:
        raise ContractError("only the dedicated quota field is permitted")
    bound = positive_quota(enrolled.max_limit)
    old = positive_quota(current.get(FIELD))
    value = positive_quota(body["port"][FIELD])
    if old > bound or value > bound or value == old:
        raise ContractError("quota outside server enrollment or unchanged")
    return value

def render_options(port, port_type, options):
    """Render Neutron's authoritative persisted field, never existing NB data.

    Used on both create and update/rebuild, including migration and unbound
    compute VIFs. Unknown/missing extension data is an error, not unlimited.
    The reviewed integration must validate eligibility before DB commit.
    """
    if FIELD not in port:
        raise ContractError("authoritative quota attribute missing")
    if OPTION in options:
        raise ContractError("competing native quota owner")
    result = dict(options)
    value = port[FIELD]
    if value is None:
        return result
    quota = positive_quota(value)
    owner = port.get("device_owner", "")
    if (port_type != "" or port.get("binding:vnic_type") != "normal"
            or not isinstance(owner, str)
            or (owner != "" and not owner.startswith("compute:"))):
        raise ContractError("quota on unsupported port type")
    result[OPTION] = str(quota)
    return result
