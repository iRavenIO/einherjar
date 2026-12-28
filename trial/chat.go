package trial

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Chat is a model behind an address that takes messages in the form of chat completions, as most gateways do.
type Chat struct {
	address *url.URL
	model   string
	key     string
	client  *http.Client
}

// NewChat takes the address above /chat/completions, such as https://models.example.com/v1. The key may be empty. It goes
// to this address alone: a redirect is not followed, and plain HTTP is taken only for this machine.
func NewChat(address, model, key string) (*Chat, error) {
	at, err := url.Parse(address)
	if err != nil || at.Host == "" || at.Scheme != "https" && at.Scheme != "http" {
		return nil, errors.New("the address of the model must be one like https://models.example.com/v1")
	}
	if at.User != nil || at.RawQuery != "" || at.ForceQuery || at.Fragment != "" {
		return nil, errors.New("the address of the model may hold no name, no password, no question mark and no hash sign")
	}
	if at.Scheme == "http" && !isLocal(at.Hostname()) {
		return nil, errors.New("the address of the model must begin with https://, unless the model runs on this machine")
	}
	if model == "" {
		return nil, errors.New("the name of the model is missing")
	}
	if strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, errors.New("the key may hold visible ASCII characters only")
	}
	return &Chat{at.JoinPath("chat/completions"), model, key, &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func isLocal(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// Host is the part of the address that a report names.
func (c *Chat) Host() string { return c.address.Host }

// Answer sends the messages and returns the text of the first choice.
func (c *Chat) Answer(ctx context.Context, messages []Message) (string, error) {
	body, err := json.Marshal(struct {
		Model    string    `json:"model"`
		Messages []Message `json:"messages"`
		Stream   bool      `json:"stream"`
	}{c.model, messages, false})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address.String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		request.Header.Set("Authorization", "Bearer "+c.key)
	}
	response, err := c.client.Do(request)
	if err != nil {
		if problem, ok := errors.AsType[*url.Error](err); ok {
			err = problem.Err // without the address
		}
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		// The body is not shown, since a gateway can repeat the request in it.
		return "", fmt.Errorf("the address answered with the status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxAnswer {
		return "", errors.New(tooLong)
	}
	var answer struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &answer); err != nil || len(answer.Choices) == 0 || answer.Choices[0].Message.Content == nil {
		return "", errors.New("the answer is not one of chat completions with a text")
	}
	return *answer.Choices[0].Message.Content, nil
}
