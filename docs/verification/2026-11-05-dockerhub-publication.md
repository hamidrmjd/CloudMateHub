# Docker Hub publication

Destination: Docker Hub account `hamid001` (explicitly supplied and authorized by the user).
Release: `2026.11.05-9a6b015f8`, with a matching `latest` tag.

Production repositories: `cloudmatehub-server`, `cloudmatehub-ui`, `cloudmatehub-gateway`, `cloudmatehub-https-manager`, and `cloudmatehub-wgdashboard`. The VPN broker shares the WireGuard integration image. The demo-agent image is excluded.

Build targets are linux/amd64 and linux/arm64. Runtime configuration, private keys, certificates, database backups, accounts, recordings and local demo state are excluded from the build context. Registry authorization remains in Docker credential storage and is never committed. Existing OAuth authorization was renewed with unchanged permissions after expiration; no new account permissions or permanent personal access token was requested.

Network timeouts required sequential builds/retries. The four backend/integration repositories were verified through Docker Hub's public tag API while the dashboard image completed its upload. Final verified digests and matching versioned/latest tags are recorded in the sibling JSON verification report; its status is complete only after all five repositories are verified.

`deployments/compose.dockerhub.yml` selects published images and removes source-build definitions. `CLOUDMATEHUB_IMAGE_COMPOSE_FILE` appends that override after the normal deployment/storage files. Resolved Compose validation confirmed all six application services select Docker Hub images without build sections. Existing volume/key settings must be preserved on upgrades. `deployments/publish-dockerhub.py` provides repeatable builds using Docker's existing credential storage; its dry-run was validated.

No running application services were redeployed for publication. No persistent application test fixtures were created or deleted. Previously requested demo devices and all real data remain preserved. Publication artifacts are intentionally retained on Docker Hub as requested. No global network settings or certificate validation were weakened. Separate Obsidian vault path was absent; repository deployment notes were updated.
