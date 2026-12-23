# Google Vertex AI setup

Use a separate Vertex profile so the endpoint and credentials stay separate
from Gemini AI Studio. You need a Google Cloud project with billing and
permission to use a model in the chosen location. Review [credential
migration](MIGRATING-2.1.md) before using an existing profile.

## Configure a profile

Replace `PROJECT_ID`, `LOCATION` and `MODEL_ID` with values from your deployment.
The CLI's default Vertex model remains unverified. Select a model available
to your project before making a request.

```sh
celeste -config vertex config --set-url https://aiplatform.googleapis.com/v1/projects/PROJECT_ID/locations/LOCATION
celeste -config vertex config --set-model MODEL_ID
```

The Google backend supports Application Default Credentials. If you use a
trusted Google credentials file, set its path on the profile. Celeste passes
the credentials to the Google client without exporting that path to child
shells. Keep the file outside your workspace.

```sh
celeste -config vertex config --set-google-credentials /absolute/path/to/credentials.json
```

Check the selected endpoint and model with `celeste -config vertex config --show`.
Start a billable session only when ready with `celeste -config vertex chat`.
Check `/limits` for the sources of available estimates. Vertex has no hosted
capability lookup in this release. See [Google provider notes](LLM_PROVIDERS.md)
for differences from AI Studio.
