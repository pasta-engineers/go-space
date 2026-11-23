package x

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gospace/internal/httpget"
)

const bearer = "Bearer AAAAAAAAAAAAAAAAAAAAANRILgAAAAAAnNwIzUejRCOuH5E6I8xnZz4puTs=1Zv7ttfk8LF81IUq16cHjhLTvJu4FA33AGWWjCpTnA"
const spaceFeatures = `{"spaces_2022_h2_clipping":true,"spaces_2022_h2_spaces_communities":true,"responsive_web_graphql_exclude_directive_enabled":true,"verified_phone_label_enabled":false,"creator_subscriptions_tweet_preview_api_enabled":true,"responsive_web_graphql_skip_user_profile_image_extensions_enabled":false,"tweetypie_unmention_optimization_enabled":true,"responsive_web_edit_tweet_api_enabled":true,"graphql_is_translatable_rweb_tweet_is_translatable_enabled":true,"view_counts_everywhere_api_enabled":true,"longform_notetweets_consumption_enabled":true,"responsive_web_twitter_article_tweet_consumption_enabled":false,"tweet_awards_web_tipping_enabled":false,"freedom_of_speech_not_reach_fetch_enabled":true,"standardized_nudges_misinfo":true,"tweet_with_visibility_results_prefer_gql_limited_actions_policy_enabled":true,"responsive_web_graphql_timeline_navigation_enabled":true,"longform_notetweets_rich_text_read_enabled":true,"longform_notetweets_inline_media_enabled":true,"responsive_web_media_download_video_enabled":false,"responsive_web_enhance_cards_enabled":false}`

type Client struct {
	HTTP    *http.Client
	Base    string
	Cookies map[string]string
}

func New(c map[string]string) *Client {
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			origin := via[0].URL
			if len(via) >= 4 || req.URL.Scheme != origin.Scheme || req.URL.Host != origin.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	return &Client{HTTP: client, Base: "https://x.com/i/api", Cookies: c}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	u := strings.TrimRight(c.Base, "/") + "/" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", bearer)
	req.Header.Set("x-csrf-token", c.Cookies["ct0"])
	for k, v := range c.Cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	data, _, err := httpget.Read(c.HTTP, req, 8<<20)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode X response: %w", err)
	}
	return nil
}

func (c *Client) graphql(ctx context.Context, operation string, variables map[string]any, features string, out any) error {
	encoded, err := json.Marshal(variables)
	if err != nil {
		return err
	}
	q := url.Values{"variables": {string(encoded)}}
	if features != "" {
		q.Set("features", features)
	}
	if err := c.get(ctx, "graphql/"+operation, q, out); err != nil {
		return fmt.Errorf("%s: %w", operation[strings.LastIndexByte(operation, '/')+1:], err)
	}
	return nil
}

func (c *Client) Space(ctx context.Context, id string) (json.RawMessage, error) {
	vars := map[string]any{"id": id, "isMetatagsQuery": true, "withReplays": true, "withListeners": true}
	var result json.RawMessage
	err := c.graphql(ctx, "xVEzTKg_mLTHubK5ayL0HA/AudioSpaceById", vars, spaceFeatures, &result)
	return result, err
}

const userFeatures = `{"hidden_profile_likes_enabled":false,"responsive_web_graphql_exclude_directive_enabled":true,"verified_phone_label_enabled":false,"subscriptions_verification_info_verified_since_enabled":true,"highlights_tweets_tab_ui_enabled":true,"creator_subscriptions_tweet_preview_api_enabled":true,"responsive_web_graphql_skip_user_profile_image_extensions_enabled":false,"responsive_web_graphql_timeline_navigation_enabled":true}`

func (c *Client) UserID(ctx context.Context, name string) (string, error) {
	type user struct {
		Result struct {
			ID string `json:"rest_id"`
		} `json:"result"`
	}
	var response struct {
		Data struct {
			User      user `json:"user"`
			Spotlight user `json:"user_result_by_screen_name"`
		} `json:"data"`
	}
	vars := map[string]any{"screen_name": name, "withSafetyModeUserFields": true}
	err := c.graphql(ctx, "oUZZZ8Oddwxs8Cd3iW3UEA/UserByScreenName", vars, userFeatures, &response)
	id := response.Data.User.Result.ID
	var status *httpget.StatusError
	if errors.As(err, &status) && status.Code == http.StatusTooManyRequests {
		err = c.graphql(ctx, "ZQEuHPrIYlvh1NAyIQHP_w/ProfileSpotlightsQuery", map[string]any{"screen_name": name}, "", &response)
		id = response.Data.Spotlight.Result.ID
	}
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("X user @%s was not found", name)
	}
	return id, nil
}

func (c *Client) LiveSpaceID(ctx context.Context, userID string) (string, error) {
	var response struct {
		Users map[string]struct {
			Spaces struct {
				Live struct {
					Audio struct {
						ID string `json:"broadcast_id"`
					} `json:"audiospace"`
				} `json:"live_content"`
			} `json:"spaces"`
		} `json:"users"`
	}
	query := url.Values{"user_ids": {userID}, "only_spaces": {"true"}}
	if err := c.get(ctx, "fleets/v1/avatar_content", query, &response); err != nil {
		return "", fmt.Errorf("look up live Space: %w", err)
	}
	id := response.Users[userID].Spaces.Live.Audio.ID
	if id == "" {
		return "", errors.New("user is not hosting a live Space")
	}
	return id, nil
}

func (c *Client) Dynamic(ctx context.Context, key string) (string, error) {
	var data struct {
		Source struct {
			Location string `json:"location"`
		} `json:"source"`
	}
	if err := c.get(ctx, "1.1/live_video_stream/status/"+url.PathEscape(key), nil, &data); err != nil {
		return "", err
	}
	if data.Source.Location == "" {
		return "", fmt.Errorf("stream location unavailable")
	}
	return data.Source.Location, nil
}
