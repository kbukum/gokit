# authz

Authorization building blocks with a canonical **RBAC + ABAC** engine and explicit default-deny semantics.

This module has **zero external dependencies**.

## Quick Start

```go
import "github.com/kbukum/gokit/authz"

engine, _ := authz.NewEngine(
    []authz.Role{
        {
            Name: "editor",
            Inherits: []string{"viewer"},
            Permissions: []authz.Permission{
                {Resource: "article", Action: "write"},
            },
        },
        {
            Name: "viewer",
            Permissions: []authz.Permission{
                {Resource: "article", Action: "read"},
            },
        },
    },
    []authz.Policy{
        {
            Name: "same-tenant-only",
            Effect: authz.EffectAllow,
            Resources: []string{"article"},
            Actions: []string{"write"},
            Conditions: []authz.Condition{{
                Source: authz.AttributeSourceSubject,
                Key: "tenant_id",
                Operator: authz.OperatorEquals,
                CompareSource: authz.AttributeSourceResource,
                CompareKey: "tenant_id",
            }},
        },
    },
)

decision := engine.Authorize(authz.Request{
    Subject: authz.Subject{
        ID: "user-1",
        Roles: []string{"editor"},
        Attributes: authz.Attributes{"tenant_id": "tenant-a"},
    },
    Resource: authz.Resource{
        Type: "article",
        Attributes: authz.Attributes{"tenant_id": "tenant-a"},
    },
    Action: "write",
})
```

## Policy rules

`NewEngine` rejects a policy with an unknown effect, operator or attribute source, no actions or resources, or a condition whose value count does not fit its operator. Deny policies fail closed: a condition whose attribute is missing counts as matched, so the deny applies unless another condition proves it does not. Allow policies require every condition to match.

## Legacy helper

`MapChecker` remains available for simple wildcard permission maps:

```go
checker := authz.NewMapChecker(map[string][]string{
    "admin": {"*:*"},
})
allowed := checker.HasPermission("admin", "article:delete")
```

## Key Types

| Symbol | Description |
| --- | --- |
| `Engine` | RBAC + ABAC authorization engine |
| `Role` | Hierarchical RBAC role with wildcard permissions |
| `Policy` | ABAC rule with allow/deny effect |
| `Condition` | Subject/resource/context attribute comparison |
| `Request` | Canonical authorization request |
| `Decision` | Authorization result with reason |
| `Checker` | Lightweight boolean permission interface |
| `MapChecker` | Legacy wildcard map-backed checker |
