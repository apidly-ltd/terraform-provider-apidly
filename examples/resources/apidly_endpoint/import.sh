# env values, model and hf_token_secret are not returned by the API. The first apply after the import adopts model and hf_token_secret in place and sends env again.
terraform import apidly_endpoint.chat <endpoint id>
