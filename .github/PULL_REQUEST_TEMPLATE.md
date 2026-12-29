## Summary

<!-- Briefly describe what changed and why. -->

## Type of change

- [ ] Bug fix (`fix`)
- [ ] Feature (`feat`)
- [ ] Refactor (`refactor`)
- [ ] Security hardening (`security`)
- [ ] Documentation / CI (`docs` / `chore`)

## Verification

- [ ] `make check` passed
- [ ] `make test` passed (Go `-race` + web unit tests)
- [ ] `make lint` passed
- [ ] Tested against real rootless Podman / systemd / Caddy (if runtime or ingress changed)

## Security checklist

- [ ] No secrets, personal domains, or credentials committed
- [ ] External input validated and sanitized (paths, env vars, URLs, headers)
- [ ] Auth / RBAC checks preserved and fail-closed
