# Tags: facts for agents

`internal/tag` holds `coolify_tag`; the `tags` set of resources is in `internal/common/tags.go`.

## Tags

- `coolify_tag` ([TagsController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/TagsController.php)):
  only `name`; Coolify stores `strtolower(trim(strip_tags(name)))`, 2 to 255 characters, so the
  provider refuses upper case (A-Z only: PHP's `strtolower` changes nothing else) and `<`
  (`common.TagName()`). Create (201) and update answer the tag; 409 when the name is taken. No GET of
  one tag: Read lists `/tags`. Delete removes the tag from all resources.
- The `tags` set of applications, databases and services (`internal/common/tags.go`): create takes
  `tags` in the body (in `Placement`). Create and update only add tags
  ([HandlesTagsApi.php#L130](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/Concerns/HandlesTagsApi.php#L130),
  `syncWithoutDetaching`), so a change goes through `POST /<kind>/{uuid}/tags` (`tag_names`)
  and `DELETE /<kind>/{uuid}/tags/{tag_uuid}`. The GET of the resource does not return tags:
  Read lists `/<kind>/{uuid}/tags`. Coolify creates missing tags and keeps a tag that is removed
  from a resource; the tests delete their tags in CheckDestroy.
