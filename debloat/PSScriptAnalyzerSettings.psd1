# PSScriptAnalyzer settings for debloat/. CI runs: Invoke-ScriptAnalyzer -Path debloat -Recurse -Settings debloat/PSScriptAnalyzerSettings.psd1
@{
    Severity     = @('Error', 'Warning')
    ExcludeRules = @(
        # The script is an interactive console program: it talks to the person at the
        # keyboard in colour, and that output is not meant for the pipeline.
        'PSAvoidUsingWriteHost'
        # Consent is the script's own: the list, the plan and "type yes" before any change.
        # -WhatIf/-Confirm on its internal helpers would only duplicate that.
        'PSUseShouldProcessForStateChangingFunctions'
        # The tests replace the script's Windows helpers with fakes of the same name and
        # parameters; not every fake uses every parameter.
        'PSReviewUnusedParameter'
    )
}
