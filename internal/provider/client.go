// Copyright github.com/dmpe 2024, 2026
// SPDX-License-Identifier: MIT

// This file is borrowed and further adjusted from https://github.com/goharbor/terraform-provider-harbor/blob/main/client/client.go
package provider

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type HttpClient interface {
	SendRequest(method string, path string, payload interface{}, statusCode int) (value []byte, respheaders string, respCode int, err error)
}

// NewTokenClient creates common HTTP client object for calling REST API
func NewTokenClient(url string, bearerToken string, insecure bool, enableTraceContext bool) *S3GridClient {
	gridClient := &S3GridClient{
		address:            url,
		token:              bearerToken,
		insecure:           insecure,
		enableTraceContext: enableTraceContext,
		httpClient:         &http.Client{},
	}

	return gridClient
}

// NewUsernamePasswordClient is used to create final Bearer Token
func NewUsernamePasswordClient(url string, username string, password string, tenant string, insecure bool, enableTraceContext bool) *S3GridClient {
	gridClient := &S3GridClient{
		address:            url,
		username:           username,
		password:           password,
		tenant:             tenant,
		insecure:           insecure,
		enableTraceContext: enableTraceContext,
		httpClient:         &http.Client{},
	}

	return gridClient
}

// addTraceparentHeader adds a W3C Trace Context traceparent header to the request
// using random trace and parent (span) IDs.
func addTraceparentHeader(req *http.Request) error {
	var traceID [16]byte
	if _, err := rand.Read(traceID[:]); err != nil {
		return fmt.Errorf("unable to generate trace ID: %w", err)
	}
	var spanID [8]byte
	if _, err := rand.Read(spanID[:]); err != nil {
		return fmt.Errorf("unable to generate span ID: %w", err)
	}
	req.Header.Set("Traceparent", fmt.Sprintf("00-%x-%x-01", traceID[:], spanID[:]))
	return nil
}

// SendRequest send a http request to create Bearer Token
func (c *S3GridClient) SendAuthorizeRequest(statusCode int) (tokenValue string, respCode int, err error) {
	var jsonD S3GridClientReturnJson

	address := c.address + api_suffix + api_auth
	client := &http.Client{}

	postRequest := &S3GridClientJson{
		AccountId: c.tenant,
		Password:  c.password,
		Username:  c.username,
		Cookie:    true,
		CsrfToken: false,
	}

	b := new(bytes.Buffer)
	if err := json.NewEncoder(b).Encode(postRequest); err != nil {
		return "", 0, err
	}

	if c.insecure {
		tr := &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
		client = &http.Client{Transport: tr}
	}

	req, err := http.NewRequest("POST", address, b)
	if err != nil {
		return "", 0, err
	}

	req.Header.Add("accept", "application/json")
	req.Header.Add("Content-Type", "application/json")

	if c.enableTraceContext {
		if err := addTraceparentHeader(req); err != nil {
			return "", 0, err
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		if resp != nil {
			return "", resp.StatusCode, err
		}
		return "", http.StatusBadGateway, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", resp.StatusCode, fmt.Errorf("unable to read authorize response: %w", err)
	}

	if statusCode != 0 && resp.StatusCode != statusCode {
		return "", resp.StatusCode, fmt.Errorf("[ERROR] unexpected status code got: %v expected: %v response: %s", resp.StatusCode, statusCode, string(body))
	}

	if err := json.Unmarshal(body, &jsonD); err != nil {
		return "", resp.StatusCode, fmt.Errorf("unable to parse authorize response: %w", err)
	}

	// returns JSON body - see provider.go
	return jsonD.Data, resp.StatusCode, nil
}

// SendRequest send a http request, with bearer token appended
func (c *S3GridClient) SendRequest(method string, path string, payload interface{}, statusCode int) (value []byte, respheaders string, respCode int, err error) {
	address := c.address + api_suffix + path
	bearer := "Bearer " + c.token
	client := &http.Client{}

	var bodyReader io.Reader = nil

	// Only encode payload if it's not nil
	if payload != nil {
		b := new(bytes.Buffer)
		err = json.NewEncoder(b).Encode(payload)
		if err != nil {
			return nil, "", 0, err
		}
		bodyReader = b
	}

	if c.insecure {
		tr := &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
		client = &http.Client{Transport: tr}
	}

	req, err := http.NewRequest(method, address, bodyReader)
	if err != nil {
		return nil, "", 0, err
	}

	// Use access token authentication if bearer token is specified
	if c.token != "" {
		req.Header.Add("Authorization", bearer)
	}

	req.Header.Add("Content-Type", "application/json")

	if c.enableTraceContext {
		if err := addTraceparentHeader(req); err != nil {
			return nil, "", 0, err
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		if resp != nil {
			return nil, "", resp.StatusCode, err
		}
		return nil, "", http.StatusBadGateway, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", resp.StatusCode, err
	}
	strbody := string(body)
	respHeaders := resp.Header

	headers, err := json.Marshal(respHeaders)
	if err != nil {
		return nil, "", resp.StatusCode, err
	}

	if statusCode != 0 && resp.StatusCode != statusCode {
		return nil, "", resp.StatusCode, fmt.Errorf("[ERROR] unexpected status code got: %v expected: %v \n %v", resp.StatusCode, statusCode, strbody)
	}

	// body is of type bytes
	return body, string(headers), resp.StatusCode, nil
}
