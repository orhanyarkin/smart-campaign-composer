// Swagger UI on the api's OpenAPI document (D-28). The document is served next to this
// page, and its server is this origin, whose nginx proxies every route to the api.
window.onload = function () {
  window.ui = SwaggerUIBundle({
    url: "./openapi.yaml",
    dom_id: "#swagger-ui",
    deepLinking: true,
    // Shows each stream's x-events list next to its schema.
    showExtensions: true,
    // Off: the default badge sends the document's URL to validator.swagger.io. Nothing
    // here leaves the machine (the page's CSP blocks it as well).
    validatorUrl: null,
    presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
    plugins: [SwaggerUIBundle.plugins.DownloadUrl],
    layout: "StandaloneLayout",
  });
};
