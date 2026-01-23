---
# Document Metadata
title: "loxilb API Development Guide"
category: "knowledge-base"
subcategory: "developer"
complexity: "medium"
target_audience: "developers"
programming_languages: ["Go"]
frameworks: ["Swagger/OpenAPI", "go-swagger"]
development_time: "30-45 minutes per endpoint"
validated_on: "loxilb latest, Go 1.23+"
last_updated: "2025-12-30"
version: "1.0"
source_type: "production"
original_file: "api-dev.md"
github_url: https://github.com/loxilb-io/loxilbdocs/blob/main/docs/api-dev.md

# WeKnora-specific metadata
weknora:
  kb_type: "Developer KB"
  conversation_strategy: "Technical guidance with code examples"
  retrieval_threshold: 0.8
  chunk_size: 1500
  overlap: 300

  tags:
    - api-development
    - rest-api
    - swagger
    - openapi
    - go-swagger
    - developer-guide
    - api-server
    - backend-development
    - programming
    - code-generation
    - handler-development

  search_keywords:
    - "loxilb API development"
    - "Swagger REST API development"
    - "go-swagger code generation"
    - "REST API handler development"
    - "OpenAPI specification loxilb"
    - "loxilb API extension"
    - "API endpoint development"
    - "Swagger handler registration"

  faq_mappings:
    - question: "How do I add a new API endpoint to loxilb?"
      section: "Swagger.yml file update"
      answer_summary: "Update swagger.yml with new path, generate server code, implement handler, register in configure_loxilb_rest_api.go"

    - question: "What is the loxilb API source architecture?"
      section: "API source Architecture"
      answer_summary: "Swagger.yml defines API, auto-generated models/operations, custom handlers in ./api/restapi/handler/"

    - question: "How do I generate API server code from Swagger?"
      section: "Creating Additional Parts with Swagger"
      answer_summary: "Use go-swagger Docker container: swagger generate server"

    - question: "Where do I implement API business logic?"
      section: "Development of Additional Partial Handlers"
      answer_summary: "Create handler functions in ./api/restapi/handler/ directory"

    - question: "How do I register a new API handler?"
      section: "Additional Partial Handler Registration"
      answer_summary: "Add handler function to configureAPI in configure_loxilb_rest_api.go"

  related_cicd_scenarios:
    - name: "N/A"
      path: "N/A"
      description: "API development is reference material, not deployment scenario"

  related_production_docs:
    - "api.md - loxilb API reference documentation"
    - "cmd-dev.md - loxicmd development guide"
    - "https.md - HTTPS configuration for loxilb API"
    - "oauth2.md - OAuth2 authentication for loxilb API"

  development_workflow:
    step_1: "Update swagger.yml with new endpoint definition"
    step_2: "Generate server code with go-swagger"
    step_3: "Implement handler logic in ./api/restapi/handler/"
    step_4: "Register handler in configure_loxilb_rest_api.go"
    step_5: "Test API endpoint with curl or Postman"

  code_structure:
    manual_code:
      - "./api/restapi/handler/ - Custom handler implementations"
      - "./api/certification/ - TLS certificates"
      - "swagger.yml - API specification"

    auto_generated:
      - "./api/models/ - Data models from Swagger definitions"
      - "./api/restapi/operations/ - Generated operation handlers"
      - "./api/restapi/server.go - Auto-generated server"
      - "./api/cmd/loxilb_rest_api-server/main.go - Entry point"

  best_practices:
    - "Never modify auto-generated files (models, operations)"
    - "Keep business logic in handler directory"
    - "Follow RESTful naming conventions"
    - "Use appropriate HTTP status codes"
    - "Document all API parameters and responses"
    - "Implement proper error handling"
    - "Version API endpoints when making breaking changes"
---

# loxilb API Development Guide

For building and extending LoxiLB API server.

## API source Architecture
```
.
├── certification
│   ├── serverca.crt
│   └── serverkey.pem
├── cmd
│   └── loxilb_rest_api-server
│       └── main.go
├── ….
├── models
│   ├── error.go
│   ├── …..
├── restapi
│   ├── configure_loxilb_rest_api.go
│   ├── …..
│   ├── handler
│   │   ├── common.go
│   │   └──…..
│   ├── operations
│   │   ├── get_config_conntrack_all.go
│   │   └── ….
│   └── server.go
└── swagger.yml

```
* Except for the ./api/restapi/handler and ./api/certification directories, the rest of the contents are automatically created.
* Add the logic for the function to the handler directory.
* Add logic to file ./api/restapi/configure_loxilb_rest_api.go

1. Swagger.yml file update
```
paths:
  '/additional/url/{param}':
    get:
      summary: Test Swagger API Server.
      description: Check Swagger API server. This basic information or architecture is for the later applications.
      parameters:
        - name: param
          in: path
          required: true
          type: string
          format: string
          description: Description of the additional url
      responses:
        '204':
          description: OK
        '400':
          description: Malformed arguments for API call
          schema:
            $ref: '#/definitions/Error'
        '401':
          description: Invalid authentication credentials

```
* path.{Set path and parameter URL}.{get,post,etc RESTful setting}.{Description}
- {Set path and parameter URL}
Set the path used in the RESTful API.
It begins with "config/" and is defined as a sub-category from a large category.
Define the parameters using the symbol {param}. The parameters are defined in the description section.
- {get,post,etc RESTful setting}
Use get, post, delete, and patch to define queries, registrations, deletions, and modifications.
- {Description}
Summary description of API
Detailed description of API
Parameters
Set the name, path, etc.
Define the content of the response

2. Creating Additional Parts with Swagger
```
# alias swagger='docker run --rm -it  --user $(id -u):$(id -g) -e GOPATH=$(go env GOPATH):/go -v $HOME:$HOME -w $(pwd) quay.io/goswagger/swagger'
# swagger generate server
```

3. Development of Additional Partial Handlers
```
package handler

import (
    "fmt"

    "github.com/go-openapi/runtime/middleware"

    "testswagger.com/restapi/operations"
)

func ConfigAdditionalUrl(params operations.GetAdditionalUrlParams) middleware.Responder {
    /////////////////////////////////////////////
    //             Add logic Here              //
    ////////////////////////////////////////////.
    return &ResultResponse{Result: fmt.Sprintf("params.param : %s", params.param)}
}

```
* Select the logic required for the ConfigAdditionalUrl portion of the handler directory. The required parameters come from operations.GetAdditionalUrlParams.

4. Additional Partial Handler Registration
```
func configureAPI(api *operations.LoxilbRestAPIAPI) http.Handler {
    ......
    // Change it by putting a function here
    api.GetAdditionalUrlHandler = operations.GetAdditionalUrlHandlerFunc(handler.ConfigAdditionalUrl)
 ….
}
```
* if api.{REST}...The Handler form is automatically generated, where if nil is erased and a handler is added to the operation function.
*    In many cases, additional generation is not possible. In that case, you can add the function by entering it separately. The name of the function consists of a combination of Method, URL, and Parameter.
