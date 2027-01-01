package provider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
	"github.com/7474/terraform-provider-tidbcloudext/internal/client"
)

// operation is an operation of the API, written as it is in the API reference.
type operation struct {
	method string
	path   string
	// url overrides path for operations whose documented path cannot be used
	// as it is.
	url string
}

func (o *operation) spec(service apispec.Service) *apispec.Operation {
	return apispec.Get(service).Operation(o.method, o.path)
}

// api is what resources, data sources and actions use to call the API.
type api struct {
	client *client.Client
	// pollInterval is the time between two requests for the state of an object.
	pollInterval time.Duration
}

var pathParameter = regexp.MustCompile(`\{[^}]*\}`)

// pathNames returns the attribute names for the parameters of a path. Some
// operations name the parameter of an object only "id".
func (o *operation) pathNames(rename map[string]string) []string {
	path := o.path
	if o.url != "" {
		path = o.url
	}
	var names []string
	for _, match := range pathParameter.FindAllString(path, -1) {
		name := strings.Trim(match, "{}")
		name = apispec.SnakeCase(name[strings.LastIndex(name, ".")+1:])
		if renamed, ok := rename[name]; ok {
			name = renamed
		}
		names = append(names, name)
	}
	return names
}

func (a *api) call(ctx context.Context, service apispec.Service, o *operation, rename map[string]string, values object, query url.Values, body any) (object, error) {
	result, err := a.callAny(ctx, service, o, rename, values, query, body)
	if err != nil {
		return nil, err
	}
	response, _ := result.(object)
	return response, nil
}

func (a *api) callAny(ctx context.Context, service apispec.Service, o *operation, rename map[string]string, values object, query url.Values, body any) (any, error) {
	path := o.path
	if o.url != "" {
		path = o.url
	}
	names := o.pathNames(rename)
	var err error
	path = pathParameter.ReplaceAllStringFunc(path, func(string) string {
		name := names[0]
		names = names[1:]
		value, _ := values[name].(string)
		if value == "" {
			err = fmt.Errorf("the value of %s is not known", name)
		}
		return url.PathEscape(value)
	})
	if err != nil {
		return nil, err
	}
	return a.client.Do(ctx, service, o.method, path, query, body)
}

// pagination parameters are handled by the provider.
var paginationParameters = []string{"page_size", "page_token", "page", "skip"}

const maxPageSize = 100

// list returns the elements of all pages. The key is the name of the list in
// the response. It is empty for a response that is a list itself.
func (a *api) list(ctx context.Context, service apispec.Service, o *operation, rename map[string]string, values object, query url.Values, key string) ([]any, error) {
	parameters := map[string]string{}
	for _, p := range o.spec(service).Params("query") {
		parameters[p.Name] = p.JSON
	}
	pageSize, pageToken, page := parameters["page_size"], parameters["page_token"], parameters["page"]

	pageQuery := url.Values{}
	for k, v := range query {
		pageQuery[k] = v
	}
	if pageSize != "" {
		pageQuery.Set(pageSize, strconv.Itoa(maxPageSize))
	}
	elements := []any{}
	for number := 1; ; number++ {
		if page != "" {
			pageQuery.Set(page, strconv.Itoa(number))
		}
		result, err := a.callAny(ctx, service, o, rename, values, pageQuery, nil)
		if err != nil {
			return nil, err
		}
		if key == "" {
			elements, _ = result.([]any)
			return elements, nil
		}
		response, _ := result.(object)
		current, _ := response[key].([]any)
		elements = append(elements, current...)

		switch {
		case pageToken != "":
			next, _ := response["nextPageToken"].(string)
			if next == "" {
				return elements, nil
			}
			if next == pageQuery.Get(pageToken) {
				return nil, errors.New("the API returned the same page token twice")
			}
			pageQuery.Set(pageToken, next)
		case page != "":
			total, _ := strconv.Atoi(stringify(response["total"]))
			if len(elements) >= total || len(current) == 0 {
				return elements, nil
			}
		default:
			return elements, nil
		}
	}
}

// queryValues converts configured values to query parameters.
func queryValues(parameters []apispec.Field, config object) url.Values {
	query := url.Values{}
	for _, p := range parameters {
		switch v := config[p.Name].(type) {
		case nil, unknownValue:
		case []any:
			for _, element := range v {
				query.Add(p.JSON, fmt.Sprint(element))
			}
		default:
			query.Set(p.JSON, fmt.Sprint(v))
		}
	}
	return query
}

// lookup returns the text at a dot-separated path of a response.
func lookup(response object, path string) string {
	name, rest, nested := strings.Cut(path, ".")
	if nested {
		next, _ := response[name].(object)
		return lookup(next, rest)
	}
	return stringify(response[name])
}

// stateCheck tells when an asynchronous operation is complete.
type stateCheck struct {
	// path is the location of the state in the response.
	path string
	// ready and failed are final states.
	ready  []string
	failed []string
	// message is the location of the error message in the response.
	message string
}

// deletedStates are the states of objects that no longer exist.
var deletedStates = []string{"DELETED", "CLEARED"}

// notFoundGrace is the number of times that an object may be missing directly
// after it was created.
const notFoundGrace = 5

// wait reads an object until it is in a final state.
func (a *api) wait(ctx context.Context, check *stateCheck, read func(context.Context) (object, error), progress func(state string)) (object, error) {
	missing := 0
	for {
		response, err := read(ctx)
		switch {
		case client.IsNotFound(err) && missing < notFoundGrace:
			missing++
		case err != nil:
			return nil, err
		default:
			state := lookup(response, check.path)
			if slices.Contains(check.ready, state) {
				return response, nil
			}
			if slices.Contains(check.failed, state) || slices.Contains(deletedStates, state) {
				message := fmt.Sprintf("the state is %s", state)
				if check.message != "" {
					if detail := lookup(response, check.message); detail != "" {
						message += ": " + detail
					}
				}
				return response, errors.New(message)
			}
			if progress != nil {
				progress(state)
			}
		}
		if err := a.sleep(ctx); err != nil {
			return nil, fmt.Errorf("waiting for the state %s: %w", strings.Join(check.ready, " or "), err)
		}
	}
}

// waitDeleted reads an object until it does not exist.
func (a *api) waitDeleted(ctx context.Context, statePath string, read func(context.Context) (object, error)) error {
	for {
		response, err := read(ctx)
		if client.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if statePath != "" && slices.Contains(deletedStates, lookup(response, statePath)) {
			return nil
		}
		if err := a.sleep(ctx); err != nil {
			return fmt.Errorf("waiting for the deletion: %w", err)
		}
	}
}

func (a *api) sleep(ctx context.Context) error {
	timer := time.NewTimer(a.pollInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
