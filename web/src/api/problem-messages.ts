import { isolate } from "../lib/direction.ts"
import { m } from "../lib/messages.ts"

/** Prefer translated codes; retain specific source diagnostics when no structured translation exists. */
export function problemMessage(
  code: string,
  status: number,
  fallback: string,
  params: Record<string, unknown> = {},
  diagnostic = "",
): string {
  if (status === 507) return m.api_error_storage_capacity()
  const hasDiagnostic = diagnostic.trim() !== "" && !/^[\w:-]+$/.test(diagnostic)
  if (
    code === "export-asset-unavailable" &&
    typeof params.recipe_title === "string" &&
    typeof params.reason_code === "string" &&
    params.reason_code
  ) {
    return m.api_export_asset_unavailable({
      title: isolate(params.recipe_title),
      reason: params.reason_code,
    })
  }
  if (
    [
      "import-invalid",
      "import-preview-invalid",
      "export-source-invalid",
      "export-too-large",
      "recipe-already-here",
    ].includes(code) &&
    hasDiagnostic
  )
    return diagnostic

  switch (code) {
    case "recent-authentication-required":
      return m.api_problem_recent_authentication_required()
    case "invitation-unavailable":
      return m.account_invitation_unavailable()
    case "invited-account-invalid":
      return m.account_invited_invalid()
    case "invited-account-name-taken":
      return m.account_invited_name_taken()
    case "invalid-credentials":
      return m.api_problem_invalid_credentials()
    case "account-conflict":
      return m.api_problem_account_conflict()
    case "token-scope-required":
      return m.api_problem_token_scope_required()
    case "tokens-unavailable":
      return m.api_problem_tokens_unavailable()
    case "origin-required":
    case "invalid-origin":
      return m.api_problem_origin_required()
    case "administrator-required":
      return m.api_problem_administrator_required()
    case "library-membership-required":
      return m.api_problem_library_membership_required()
    case "authentication-required":
      return m.api_problem_authentication_required()
    case "csrf-required":
      return m.api_problem_csrf_required()
    case "deletion-confirmation-required":
      return m.api_problem_deletion_confirmation_required()
    case "local-mode-enabled":
      return m.api_problem_local_mode_enabled()
    case "invalid-role":
      return m.api_problem_invalid_role()
    case "invalid-audit-filter":
      return m.api_problem_invalid_audit_filter()
    case "passkeys-unavailable":
      return m.api_problem_passkeys_unavailable()
    case "public-url-unavailable":
      return m.api_problem_public_url_unavailable()
    case "account-unavailable":
    case "libraries-unavailable":
    case "session-unavailable":
      return m.api_problem_account_unavailable()

    case "access-denied":
      return m.api_problem_access_denied()
    case "asset-derivative-unavailable":
      return m.api_problem_asset_derivative_unavailable()
    case "asset-invalid":
      return m.api_problem_asset_invalid()
    case "asset-not-found":
      return m.api_problem_asset_not_found()
    case "cooking-invalid":
      return m.api_problem_cooking_invalid()
    case "export-source-empty":
      return m.api_problem_export_source_empty()
    case "export-source-invalid":
      return m.api_problem_export_source_invalid()
    case "export-too-large":
      return m.api_problem_export_too_large()
    case "import-invalid":
      return m.api_problem_import_invalid()
    case "import-job-not-found":
      return m.api_problem_import_job_not_found()
    case "import-job-not-resumable":
      return m.api_problem_import_job_not_resumable()
    case "import-preview-busy":
      return m.api_problem_import_preview_busy()
    case "import-preview-expired":
      return m.api_problem_import_preview_expired()
    case "import-preview-invalid":
      return m.api_problem_import_preview_invalid()
    case "import-preview-stale":
      return m.api_problem_import_preview_stale()
    case "import-preview-too-large":
      return m.api_problem_import_preview_too_large()
    case "import-state-conflict":
      return m.api_problem_import_state_conflict()
    case "internal-error":
      return m.api_problem_internal_error()
    case "invalid-if-match":
      return m.api_problem_invalid_if_match()
    case "organization-invalid":
      return m.api_problem_organization_invalid()
    case "organization-state-conflict":
      return m.api_problem_organization_state_conflict()
    case "precondition-required":
      return m.api_problem_precondition_required()
    case "print-artifact-invariant":
      return m.api_problem_print_artifact_invariant()
    case "print-busy":
      return m.api_problem_print_busy()
    case "print-document-not-found":
      return m.api_problem_print_document_not_found()
    case "print-render-failed":
      return m.api_problem_print_render_failed()
    case "print-request-timeout":
      return m.api_problem_print_request_timeout()
    case "print-source-ambiguous":
      return m.api_problem_print_source_ambiguous()
    case "print-source-empty":
      if (params.source === "shopping_list") return m.api_problem_print_shopping_list_empty()
      if (params.source === "meal_plan") return m.api_problem_print_meal_plan_empty()
      return m.api_problem_print_source_empty()
    case "print-timeout":
      return m.api_problem_print_timeout()
    case "print-unsupported-characters":
      return m.api_problem_print_unsupported_characters()
    case "recipe-already-here":
      return m.api_problem_recipe_already_here()
    case "recipe-conflict":
      return m.api_problem_recipe_conflict()
    case "tag-name-conflict":
      return m.api_problem_tag_name_conflict()
    case "facet-name-conflict":
      return m.api_problem_facet_name_conflict()
    case "recipe-document-identity-change":
      return m.api_problem_recipe_document_identity_change()
    case "recipe-invalid":
      return m.api_problem_recipe_invalid()
    case "recipe-not-found":
      return m.api_problem_recipe_not_found()
    case "recipe-refresh-stale":
      return m.api_problem_recipe_refresh_stale()
    case "recipe-request-invalid":
      return m.api_problem_recipe_request_invalid()
    case "recipe-revision-conflict":
      return m.api_problem_recipe_revision_conflict()
    case "recipe-source-baseline-missing":
      return m.api_problem_recipe_source_baseline_missing()
    case "recipe-state-conflict":
      return m.api_problem_recipe_state_conflict()
    case "revision-conflict":
      return m.api_problem_revision_conflict()
    case "search-invalid":
      return m.api_problem_search_invalid()
    case "service-unavailable":
      return m.api_problem_service_unavailable()
    case "source-not-found":
      return m.api_problem_source_not_found()
    case "sref-invalid":
      return m.api_problem_sref_invalid()
  }
  // Application and source-adapter diagnostics may contain recipe titles and
  // actionable causes unavailable in older or newer clients. Do not discard them.
  if (code && code !== "about:blank" && hasDiagnostic) return diagnostic
  switch (status) {
    case 400:
    case 422:
      return m.api_error_invalid()
    case 401:
      return m.api_error_authentication()
    case 403:
      return m.api_error_forbidden()
    case 404:
      return m.api_error_not_found()
    case 409:
    case 412:
    case 428:
      return m.api_error_conflict()
    case 413:
      return m.api_error_too_large()
    case 429:
      return m.api_error_rate_limit()
    default:
      return status >= 500 ? m.api_error_unavailable() : fallback
  }
}

export function violationMessage(): string {
  return m.api_error_field_invalid()
}
