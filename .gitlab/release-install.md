## Install

```sh
helm install ai-operator oci://${CI_REGISTRY_IMAGE}/charts/ai-operator --version ${CI_COMMIT_TAG} \
  --namespace ai-operator-system --create-namespace \
  --set image.repository=${CI_REGISTRY_IMAGE} \
  --set agent.image.repository=${CI_REGISTRY_IMAGE}/agent \
  --set 'agent.namespaces={agents}' --set agent.createNamespaces=true
```

Images: `${CI_REGISTRY_IMAGE}:${CI_COMMIT_TAG}`, `${CI_REGISTRY_IMAGE}/agent:${CI_COMMIT_TAG}`
